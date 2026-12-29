package wm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/matiri132/claudio/internal/pathutil"
)

// ipc talks to i3 or sway, which share the command language and the JSON
// replies of their IPC.
type ipc struct {
	env  Env
	name string // shown to the user
	tool string // i3-msg or swaymsg
	// byRole: windows can be matched by WM_WINDOW_ROLE (X11 only).
	byRole bool
}

func (c ipc) Name() string { return c.name }

// quote makes s an i3 quoted string: backslashes and double quotes escaped.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// exact is a regular expression that matches s and nothing else.
func exact(s string) string { return "^" + regexp.QuoteMeta(s) + "$" }

// command runs an i3 command (possibly several, comma-separated) and
// reports whether every part succeeded. The tools exit 0 even when a
// command fails; success is in the JSON reply.
func (c ipc) command(cmd string) bool {
	out, _ := c.env.Run(c.tool, cmd)
	compact := strings.ReplaceAll(out, " ", "")
	return strings.Contains(compact, `"success":true`) && !strings.Contains(compact, `"success":false`)
}

// matching runs cmd on the window: by role where the manager can, by title
// marker otherwise.
func (c ipc) matching(w WindowID, cmd string) error {
	if c.byRole && w.Role != "" && c.command(`[window_role=`+quote(exact(w.Role))+`] `+cmd) {
		return nil
	}
	if w.Marker != "" && c.command(`[title=`+quote(regexp.QuoteMeta(w.Marker))+`] `+cmd) {
		return nil
	}
	return ErrNotFound
}

// Decorate turns on the window's title bar and draws it in the given
// colours, with the label in bold. i3 and sway accept Pango markup in
// title_format when the configured font is a Pango font; with another font
// the markup shows as text, which is ugly but harmless.
func (c ipc) Decorate(w WindowID, d Decoration) error {
	return c.matching(w, "border normal, title_format "+quote(pangoHeader(d)))
}

// headerPad makes the coloured background reach the right edge: Pango only
// paints behind text, so the text is padded past any window width. i3 cuts
// it with an ellipsis.
var headerPad = strings.Repeat(" ", 300)

func pangoHeader(d Decoration) string {
	bg, fg := d.Background, d.Foreground
	if !isHexColor(bg) {
		bg = "#555555"
	}
	if !isHexColor(fg) {
		fg = "#ffffff"
	}
	text := ""
	if t := pangoText(d.Text); t != "" {
		text = "  " + t
	}
	return "<span background='" + bg + "' foreground='" + fg + "'><b>  " + pangoText(d.Label) + "  </b>" + text + headerPad + "</span>"
}

// pangoText makes text safe inside Pango markup and i3's title_format: the
// session title is written by a model. Markup characters are escaped, line
// breaks and control characters dropped, and "%" replaced because
// title_format reads it as a placeholder (%title, %class).
func pangoText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || r == 0x7f:
			return -1
		case r == '%':
			return '％'
		}
		return r
	}, s)
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "'", "&apos;", `"`, "&quot;").Replace(strings.TrimSpace(s))
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func isHexColor(s string) bool { return hexColor.MatchString(s) }

// Focus matches by role first, which is set when the window is created and
// never changes, and by the title marker second, for windows opened by an
// emulator that cannot set a role.
func (c ipc) Focus(w WindowID) error { return c.matching(w, "focus") }

// Close asks the window to close, as the user's "kill" binding does. The
// terminal then hangs up on the session's process.
func (c ipc) Close(w WindowID) error { return c.matching(w, "kill") }

type swayManager struct{ ipc }

// i3Manager adds layouts: i3 can rebuild a workspace from a layout file
// whose empty containers wait for ("swallow") windows matching criteria.
type i3Manager struct{ ipc }

var (
	_ LayoutManager   = (*i3Manager)(nil)
	_ WindowLister    = (*i3Manager)(nil)
	_ FocusReporter   = (*i3Manager)(nil)
	_ FocusReporter   = (*swayManager)(nil)
	_ WorkspaceLister = (*i3Manager)(nil)
	_ Locator         = (*i3Manager)(nil)
	_ Closer          = (*i3Manager)(nil)
	_ Locator         = (*swayManager)(nil)
	_ Closer          = (*swayManager)(nil)
)

type i3Node struct {
	Type    string   `json:"type"`
	Focused bool     `json:"focused"`
	Name    string   `json:"name"`
	Layout  string   `json:"layout"`
	Percent *float64 `json:"percent"`
	Window  *int64   `json:"window"`
	AppID   string   `json:"app_id"` // sway: a native Wayland window, with no X11 window
	Props   *struct {
		Role string `json:"window_role"`
	} `json:"window_properties"`
	Nodes []i3Node `json:"nodes"`
	// Floating windows: searched by Workspace, never part of a layout.
	Floating []i3Node `json:"floating_nodes"`
}

var i3Splits = map[string]string{"splith": "h", "splitv": "v", "tabbed": "tabbed", "stacked": "stacked"}

// tree reads the layout tree. i3 and sway share its format.
func (c ipc) tree() (i3Node, error) {
	out, err := c.env.Run(c.tool, "-t", "get_tree")
	if err != nil {
		return i3Node{}, fmt.Errorf("%s -t get_tree: %w", c.tool, err)
	}
	var root i3Node
	if err := json.Unmarshal([]byte(out), &root); err != nil {
		return i3Node{}, fmt.Errorf("%s -t get_tree: %w", c.tool, err)
	}
	return root, nil
}

// scratchpad is the hidden workspace i3 and sway keep scratchpad windows
// on; it is not a place the user can switch to.
const scratchpad = "__i3_scratch"

// Workspace finds the window the same way Focus does: by role where the
// manager can, by title marker otherwise.
func (c ipc) Workspace(w WindowID) (string, error) {
	root, err := c.tree()
	if err != nil {
		return "", err
	}
	var walk func(n i3Node, ws string) (string, bool)
	walk = func(n i3Node, ws string) (string, bool) {
		if n.Type == "workspace" {
			ws = n.Name
		}
		if n.Window != nil && c.holds(n, w) {
			return ws, true
		}
		for _, list := range [][]i3Node{n.Nodes, n.Floating} {
			for _, child := range list {
				if found, ok := walk(child, ws); ok {
					return found, true
				}
			}
		}
		return "", false
	}
	ws, ok := walk(root, "")
	switch {
	case !ok:
		return "", ErrNotFound
	case ws == scratchpad:
		return "", nil
	}
	return ws, nil
}

// Windows lists the windows that carry a claudio role, in tree order.
func (m *i3Manager) Windows() ([]Placement, error) {
	root, err := m.tree()
	if err != nil {
		return nil, err
	}
	var out []Placement
	var walk func(n i3Node, ws string, floating bool)
	walk = func(n i3Node, ws string, floating bool) {
		if n.Type == "workspace" {
			ws = n.Name
		}
		if n.Window != nil && n.Props != nil && strings.HasPrefix(n.Props.Role, RolePrefix) {
			p := Placement{Window: WindowID{Role: n.Props.Role}, Workspace: ws, Floating: floating}
			if ws == scratchpad {
				p.Workspace = ""
			}
			out = append(out, p)
		}
		for _, c := range n.Nodes {
			walk(c, ws, floating)
		}
		for _, c := range n.Floating {
			walk(c, ws, true)
		}
	}
	walk(root, "", false)
	return out, nil
}

// Focused is the identity of the focused window: its claudio role, when
// the manager matches by role, and the marker at the end of its title.
// Both are empty when the focus is on a window claudio did not open.
func (c ipc) Focused() (WindowID, error) {
	root, err := c.tree()
	if err != nil {
		return WindowID{}, err
	}
	var find func(n i3Node) (WindowID, bool)
	find = func(n i3Node) (WindowID, bool) {
		if n.Focused {
			var w WindowID
			if n.Window != nil || n.AppID != "" {
				if c.byRole && n.Props != nil && strings.HasPrefix(n.Props.Role, RolePrefix) {
					w.Role = n.Props.Role
				}
				w.Marker = MarkerIn(n.Name)
			}
			return w, true
		}
		for _, k := range append(append([]i3Node(nil), n.Nodes...), n.Floating...) {
			if w, ok := find(k); ok {
				return w, true
			}
		}
		return WindowID{}, false
	}
	w, _ := find(root)
	return w, nil
}

// Workspaces lists every workspace that holds a window, in tree order,
// with what is on it. Floating windows count: they sit on the workspace.
func (m *i3Manager) Workspaces() ([]WorkspaceWindows, error) {
	root, err := m.tree()
	if err != nil {
		return nil, err
	}
	var out []WorkspaceWindows
	var fill func(n i3Node, w *WorkspaceWindows, floating bool)
	fill = func(n i3Node, w *WorkspaceWindows, floating bool) {
		if n.Window != nil {
			switch {
			case n.Props != nil && strings.HasPrefix(n.Props.Role, RolePrefix):
				w.Sessions = append(w.Sessions, Placement{Window: WindowID{Role: n.Props.Role}, Workspace: w.Name, Floating: floating})
			case strings.TrimSpace(n.Name) == HomeTitle:
				w.Home = true
			default:
				w.Others++
			}
		}
		for _, c := range n.Nodes {
			fill(c, w, floating)
		}
		for _, c := range n.Floating {
			fill(c, w, true)
		}
	}
	var find func(n i3Node)
	find = func(n i3Node) {
		if n.Type == "workspace" {
			if n.Name == scratchpad {
				return
			}
			w := WorkspaceWindows{Name: n.Name}
			fill(n, &w, false)
			if len(w.Sessions) > 0 || w.Home || w.Others > 0 {
				out = append(out, w)
			}
			return
		}
		for _, c := range n.Nodes {
			find(c)
		}
	}
	find(root)
	return out, nil
}

// holds reports whether a window node carries the identity.
func (c ipc) holds(n i3Node, w WindowID) bool {
	if c.byRole && w.Role != "" && n.Props != nil && n.Props.Role == w.Role {
		return true
	}
	return w.Marker != "" && strings.Contains(n.Name, w.Marker)
}

// Snapshot walks the live tree. Floating windows are not part of a tiling
// layout and are left out; they reopen tiled.
func (m *i3Manager) Snapshot(windows []WindowID) ([]Layout, error) {
	want := map[string]bool{}
	for _, w := range windows {
		if w.Role != "" {
			want[w.Role] = true
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	root, err := m.tree()
	if err != nil {
		return nil, err
	}
	var layouts []Layout
	var findWorkspaces func(n i3Node)
	findWorkspaces = func(n i3Node) {
		if n.Type == "workspace" {
			if node, ok := convert(n, want); ok {
				// The workspace itself is the root: it always takes the
				// whole screen and keeps its own split direction.
				if node.Window != "" {
					node = Node{Split: i3Splits[n.Layout], Children: []Node{node}}
				}
				node.Percent = 1
				layouts = append(layouts, Layout{Workspace: n.Name, Root: node})
			}
			return
		}
		for _, c := range n.Nodes {
			findWorkspaces(c)
		}
	}
	findWorkspaces(root)
	return layouts, nil
}

// convert keeps the wanted windows and the splits that contain them. A
// split left with one child is replaced by that child, which takes the
// split's share of its parent.
func convert(n i3Node, want map[string]bool) (Node, bool) {
	pct := 0.0
	if n.Percent != nil {
		pct = *n.Percent
	}
	if n.Window != nil {
		if n.Props == nil || !want[n.Props.Role] {
			return Node{}, false
		}
		return Node{Percent: pct, Window: n.Props.Role}, true
	}
	var kids []Node
	for _, c := range n.Nodes {
		if k, ok := convert(c, want); ok {
			kids = append(kids, k)
		}
	}
	switch len(kids) {
	case 0:
		return Node{}, false
	case 1:
		kids[0].Percent = pct
		return kids[0], true
	}
	split, known := i3Splits[n.Layout]
	if !known {
		split = "h"
	}
	return Node{Split: split, Percent: pct, Children: kids}, true
}

// appendLayout is the i3 layout file for a Node: containers with their
// layout and percentage, and windows replaced by empty containers that
// swallow the window with the same role.
func appendLayout(n Node) map[string]any {
	out := map[string]any{"type": "con"}
	if n.Percent > 0 {
		out["percent"] = n.Percent
	}
	if n.Window != "" {
		out["swallows"] = []map[string]string{{"window_role": exact(n.Window)}}
		return out
	}
	for k, v := range i3Splits {
		if v == n.Split {
			out["layout"] = k
		}
	}
	var kids []map[string]any
	for _, c := range n.Children {
		kids = append(kids, appendLayout(c))
	}
	out["nodes"] = kids
	return out
}

// newWorkspace returns the name of a workspace that does not exist yet:
// "N: label" with the lowest number no workspace uses, so the user can
// still reach it with the usual $mod+N binding. i3 lists only workspaces
// that hold windows or are on screen, so a number that is not listed
// names an empty workspace.
func (m *i3Manager) newWorkspace(label string) (string, error) {
	out, err := m.env.Run(m.tool, "-t", "get_workspaces")
	if err != nil {
		return "", fmt.Errorf("%s -t get_workspaces: %w", m.tool, err)
	}
	var list []struct {
		Num  int    `json:"num"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return "", fmt.Errorf("%s -t get_workspaces: %w", m.tool, err)
	}
	used := map[int]bool{}
	names := map[string]bool{}
	for _, w := range list {
		used[w.Num] = true
		names[w.Name] = true
	}
	for n := 1; n < 1000; n++ {
		name := strconv.Itoa(n)
		if label != "" {
			name += ": " + label
		}
		if !used[n] && !names[name] {
			return name, nil
		}
	}
	return "", fmt.Errorf("no free workspace number for %q", label)
}

// workspaceNumber matches the number i3 reads at the start of a workspace
// name ("4", "4: docs", "7 docs") and what follows it.
var workspaceNumber = regexp.MustCompile(`^\d+(?::\s*|\s+)?`)

// workspaceLabel is a workspace name without its number: "4: docs" and
// "4 docs" give "docs", "4" gives "".
func workspaceLabel(name string) string {
	return strings.TrimSpace(workspaceNumber.ReplaceAllString(strings.TrimSpace(name), ""))
}

// layoutDir holds the layout file while i3 reads it. It is under claudio's
// cache and not the system temp dir: i3 must be able to open the path.
func layoutDir() string { return filepath.Join(pathutil.CacheDir(), "wm") }

func (m *i3Manager) Restore(l Layout, name string) (string, error) {
	if len(l.Windows()) == 0 {
		return "", fmt.Errorf("layout of %q has no windows", l.Workspace)
	}
	label := strings.TrimSpace(name)
	if label == "" {
		label = workspaceLabel(l.Workspace)
	}
	// Quotes would end the workspace name in the i3 command.
	label = strings.NewReplacer(`"`, "", `\`, "").Replace(label)
	ws, err := m.newWorkspace(label)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(appendLayout(l.Root), "", " ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(layoutDir(), 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(layoutDir(), "layout-*.json")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if !m.command("workspace " + quote(ws)) {
		return "", fmt.Errorf("could not switch to workspace %q", ws)
	}
	if !m.command("append_layout " + quote(f.Name())) {
		return "", fmt.Errorf("i3 rejected the layout for workspace %q", ws)
	}
	return ws, nil
}
