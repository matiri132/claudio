// Package wm is claudio's only contact with the window manager. Everything
// that focuses, decorates or arranges session windows goes through the
// Manager interface, so supporting another window manager means adding one
// implementation here and nothing elsewhere.
//
// A Manager always focuses windows. Arranging them (saving a workspace's
// layout and rebuilding it later) is an optional capability, LayoutManager:
// callers type-assert and skip what the desktop cannot do.
//
// Windows are identified by a WindowID that claudio sets when it opens the
// window: a WM_WINDOW_ROLE given to the terminal emulator, which exists from
// the moment the window is created, and a marker in the window title, which
// arrives a moment later. Managers use whichever they can match.
package wm

import (
	"errors"
	"os"
	"os/exec"
	"strings"
)

// RolePrefix starts the WM_WINDOW_ROLE of every window claudio opens for a
// session.
const RolePrefix = "claudio-"

// HomeTitle is the title claudio gives the terminal it runs in, so its own
// window can be told apart from other windows on a workspace.
const HomeTitle = "claudio"

// WindowID identifies the window of one session.
type WindowID struct {
	// Role is the WM_WINDOW_ROLE the terminal emulator sets on the window
	// ("claudio-<session id>"). Empty when the emulator cannot set one.
	Role string
	// Marker is the tag claudio puts at the end of the window title
	// ("[1a2b3c4d]"). Empty when only the role is known.
	Marker string
}

// ForSession returns the identity claudio gives the window of a session.
func ForSession(sessionID string) WindowID {
	id := strings.ToLower(strings.TrimSpace(sessionID))
	if id == "" {
		return WindowID{}
	}
	return WindowID{Role: RolePrefix + id, Marker: Marker(id)}
}

// ParseWindowArg turns a command-line argument into a WindowID: a role when
// it starts with RolePrefix, otherwise a session id.
func ParseWindowArg(arg string) WindowID {
	if strings.HasPrefix(arg, RolePrefix) {
		return WindowID{Role: arg}
	}
	return ForSession(arg)
}

// Manager is a window manager claudio can talk to.
type Manager interface {
	// Name is the manager's name as shown to the user ("i3").
	Name() string
	// Focus brings the window to the front. On managers with workspaces it
	// also switches to the window's workspace.
	Focus(w WindowID) error
}

// LayoutManager is the optional capability of saving how a workspace's
// windows are arranged and rebuilding that arrangement later.
type LayoutManager interface {
	// Snapshot returns the layout of every workspace that holds at least
	// one of the given windows. Other windows on those workspaces are left
	// out of the layout.
	Snapshot(windows []WindowID) ([]Layout, error)
	// Restore switches to a new, empty workspace labelled name (the
	// label of the saved workspace when name is "") and prepares it so
	// the windows of the layout take their saved places as they open. It
	// returns the workspace it used.
	Restore(l Layout, name string) (string, error)
}

// Placement is one of claudio's session windows and where it is.
type Placement struct {
	Window WindowID
	// Workspace is the name of the workspace that holds the window, ""
	// for a window on no workspace (i3's scratchpad).
	Workspace string
	// Floating windows are not part of a tiling layout.
	Floating bool
}

// SessionID is the session claudio opened the window for, taken from its
// role. "" when the window has no claudio role.
func (p Placement) SessionID() string {
	id, ok := strings.CutPrefix(p.Window.Role, RolePrefix)
	if !ok {
		return ""
	}
	return id
}

// WindowLister is the optional capability of listing every window claudio
// opened for a session, wherever it is. Only managers that can match
// windows by role provide it: a title marker is too short to name a
// session.
type WindowLister interface {
	Windows() ([]Placement, error)
}

// FocusReporter is the optional capability of telling which window has
// the focus, so claudio knows the user looked at a session. i3 and sway
// provide it.
type FocusReporter interface {
	Focused() (WindowID, error)
}

// Is reports whether the window is the one claudio opened for the session:
// by role when it has one, else by the marker in its title.
func (w WindowID) Is(sessionID string) bool {
	id := ForSession(sessionID)
	if w.Role != "" {
		return w.Role == id.Role
	}
	return w.Marker != "" && w.Marker == id.Marker
}

// WorkspaceWindows is what one workspace holds.
type WorkspaceWindows struct {
	// Name is the workspace's name as the user sees it ("3", "7 docs").
	Name string
	// Sessions are the windows claudio opened for a session, in tree order.
	Sessions []Placement
	// Home: claudio's own window (titled HomeTitle) is on the workspace.
	Home bool
	// Others counts every other window: browsers, plain terminals,
	// sessions claudio did not open.
	Others int
}

// WorkspaceLister is the optional capability of listing every workspace
// with its windows, so claudio can tell a workspace that holds only its
// sessions from one shared with other programs. The scratchpad is not a
// workspace and is left out, as are workspaces with no window.
type WorkspaceLister interface {
	Workspaces() ([]WorkspaceWindows, error)
}

// Closer is the optional capability of closing a window, which ends the
// program running in it: the terminal hangs up on the session's process.
type Closer interface {
	Close(w WindowID) error
}

// Decoration is the header of a session window.
type Decoration struct {
	Label      string // shown first, in bold: the client
	Text       string // the rest: tickets and summary
	Background string // "#rrggbb"
	Foreground string // "#rrggbb", readable on Background
}

// Decorator is the optional capability of giving a window a header of its
// own: a title bar with text and colours chosen per window.
type Decorator interface {
	Decorate(w WindowID, d Decoration) error
}

// Locator is the optional capability of telling which workspace holds a
// window, so messages about a session can say where it is.
type Locator interface {
	// Workspace returns the name of the workspace that holds the window as
	// the user sees it ("2", "7 docs"). It returns ErrNotFound when no
	// window carries the identity, and "" with no error for a window that
	// is on no workspace (i3's scratchpad).
	Workspace(w WindowID) (string, error)
}

// Layout is the arrangement of claudio's windows on one workspace, in a
// form that belongs to claudio and not to any window manager.
type Layout struct {
	// Workspace is the name the workspace had when the layout was saved.
	Workspace string `json:"workspace"`
	Root      Node   `json:"root"`
}

// Node is a split container or a window.
type Node struct {
	// Split is how the children are arranged: "h" side by side, "v" one
	// above the other, "tabbed" or "stacked". Empty for a window.
	Split string `json:"split,omitempty"`
	// Percent is the share of the parent this node takes, 0 to 1.
	Percent float64 `json:"percent,omitempty"`
	// Window is the role of the window this leaf holds.
	Window   string `json:"window,omitempty"`
	Children []Node `json:"children,omitempty"`
}

// Windows lists the roles of every window in the layout, in tree order.
func (l Layout) Windows() []string {
	var out []string
	var walk func(n Node)
	walk = func(n Node) {
		if n.Window != "" {
			out = append(out, n.Window)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(l.Root)
	return out
}

// Only returns the layout with just the windows keep accepts, rebuilt the
// way Snapshot builds one: a split left with one child is replaced by that
// child, and the shares of the children that remain are scaled so they
// fill their parent again. ok is false when no window is left.
func (l Layout) Only(keep func(role string) bool) (Layout, bool) {
	root, ok := only(l.Root, keep)
	if !ok {
		return Layout{}, false
	}
	if root.Window != "" {
		root = Node{Split: l.Root.Split, Children: []Node{root}}
		root.Children[0].Percent = 1
	}
	root.Percent = 1
	return Layout{Workspace: l.Workspace, Root: root}, true
}

func only(n Node, keep func(string) bool) (Node, bool) {
	if n.Window != "" {
		return n, keep(n.Window)
	}
	var kids []Node
	for _, c := range n.Children {
		if k, ok := only(c, keep); ok {
			kids = append(kids, k)
		}
	}
	switch len(kids) {
	case 0:
		return Node{}, false
	case 1:
		kids[0].Percent = n.Percent
		return kids[0], true
	}
	sum := 0.0
	for _, k := range kids {
		sum += k.Percent
	}
	if sum > 0 {
		for i := range kids {
			kids[i].Percent /= sum
		}
	}
	return Node{Split: n.Split, Percent: n.Percent, Children: kids}, true
}

// ErrUnsupported means no supported window manager was found.
var ErrUnsupported = errors.New("no supported window manager found (i3, sway, Hyprland, or X11 with xdotool)")

// ErrNotFound means the manager works but no window carries the identity:
// the session was not opened from claudio, or its window is gone.
var ErrNotFound = errors.New("no window is labelled with this session")

// Runner runs a command and returns its combined output.
type Runner func(name string, args ...string) (string, error)

// Env is what a manager needs from the system. Tests replace it.
type Env struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
	Run      Runner
}

// SystemEnv is the real desktop.
func SystemEnv() Env {
	return Env{
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
		Run: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		},
	}
}

func (e Env) has(tool string) bool {
	_, err := e.LookPath(tool)
	return err == nil
}

// Detect returns the manager of the running desktop, or a manager whose
// every call fails with ErrUnsupported.
func Detect(e Env) Manager {
	desktop := strings.ToLower(e.Getenv("XDG_CURRENT_DESKTOP"))
	switch {
	case (e.Getenv("I3SOCK") != "" || strings.Contains(desktop, "i3")) && e.has("i3-msg"):
		return &i3Manager{ipc{env: e, name: "i3", tool: "i3-msg", byRole: true}}
	case (e.Getenv("SWAYSOCK") != "" || strings.Contains(desktop, "sway")) && e.has("swaymsg"):
		// WM_WINDOW_ROLE is an X11 property: native Wayland windows under
		// sway do not have one, so sway matches by title only.
		return &swayManager{ipc{env: e, name: "sway", tool: "swaymsg"}}
	case e.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" && e.has("hyprctl"):
		return &hyprlandManager{env: e}
	case e.Getenv("DISPLAY") != "" && e.has("xdotool"):
		return &x11Manager{env: e}
	}
	return none{}
}

// Capabilities lists what a manager can do, for status output.
func Capabilities(m Manager) []string {
	if _, ok := m.(none); ok {
		return nil
	}
	caps := []string{"focus"}
	if _, ok := m.(LayoutManager); ok {
		caps = append(caps, "layouts")
	}
	if _, ok := m.(Decorator); ok {
		caps = append(caps, "headers")
	}
	if _, ok := m.(Locator); ok {
		caps = append(caps, "workspaces")
	}
	if _, ok := m.(WindowLister); ok {
		caps = append(caps, "window list")
	}
	if _, ok := m.(Closer); ok {
		caps = append(caps, "close")
	}
	return caps
}

type none struct{}

func (none) Name() string         { return "none" }
func (none) Focus(WindowID) error { return ErrUnsupported }
