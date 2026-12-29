package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/tui/table"
	"github.com/matiri132/claudio/internal/tui/theme"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/mover"
	"github.com/matiri132/claudio/internal/pathutil"
)

type moveDirLoadedMsg struct {
	dir     string
	entries []moveEntry
	err     error
}

type moveResultMsg struct {
	sessionID string
	newPath   string
	err       error
}

type moveEntry struct {
	Name string
	Path string
}

// consolidatePending holds the state for an in-flight :consolidate
// confirmation. source is a copy (not a pointer) because the
// underlying groups slice gets rebuilt on every refresh and we'd lose
// the reference mid-confirmation otherwise.
type consolidatePending struct {
	source domain.Group
	target string
	count  int
}

// moveRowKind discriminates the synthetic rows in the directory picker so
// Enter dispatch doesn't rely on fragile index arithmetic.
type moveRowKind int

type moveRowItem struct {
	kind  moveRowKind
	entry moveEntry // valid only when kind == moveRowDir
}

// RemoveCursorFromGroup is the inverse of AddCursorToGroup.
func (v *SessionsView) RemoveCursorFromGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group rm needs an auto-group row under the cursor")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.RemoveFromGroup(g.Path, name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("removed " + pathutil.FriendlyName(g.Path) + " from " + name)
	v.rebuildTable()
}

// RequestMove validates the cursor session and opens the directory picker
// starting at the parent of the session's current cwd. Returns an error
// suitable for the status line if the request can't proceed.
func (v *SessionsView) RequestMove() (tea.Cmd, error) {
	s := v.CursorSession()
	if s == nil {
		return nil, fmt.Errorf(":move needs a session row (in detail or describe view)")
	}
	if s.Live {
		return nil, fmt.Errorf("session is live (pid %d) — refusing to move", s.LivePID)
	}
	if v.mode == modeGroups {
		s = v.enterProjectOf(s) // asked from the activity panel
	}
	startDir := filepath.Dir(s.Cwd)
	if startDir == "" || startDir == "." {
		startDir = pathutil.Home()
	}
	if fi, err := os.Stat(startDir); err != nil || !fi.IsDir() {
		startDir = pathutil.Home()
	}
	startDir = clampToHome(startDir)
	v.pendingMoveSession = s
	v.moveBrowserDir = startDir
	v.cursorMoveName = ""
	v.mode = modeMove
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadMoveDirCmd(startDir), spinnerTickCmd()), nil
}

// RequestMoveTo is the inline variant of RequestMove: bypasses the
// filesystem browser by accepting a typed target. Validates the
// target and jumps straight to modeConfirmMove with the same pending
// state the browser path would have set, so the existing confirm
// card and execution path are reused unchanged.
func (v *SessionsView) RequestMoveTo(target string) (tea.Cmd, error) {
	s := v.CursorSession()
	if s == nil {
		return nil, fmt.Errorf(":move-to needs a session row (in detail or describe view)")
	}
	if s.Live {
		return nil, fmt.Errorf("session is live (pid %d) — refusing to move", s.LivePID)
	}
	abs, err := resolveTargetCwd(target, s.Cwd)
	if err != nil {
		return nil, err
	}
	if abs == s.Cwd {
		return nil, fmt.Errorf("session is already at %s", abs)
	}
	if v.mode == modeGroups {
		s = v.enterProjectOf(s) // asked from the activity panel
	}
	cp := *s
	v.pendingMoveSession = &cp
	v.pendingMoveDest = abs
	v.mode = modeConfirmMove
	return nil, nil
}

// RequestConsolidate validates the cursor group and the typed target,
// then opens the consolidate-confirm card. The target is resolved
// with `~/` expansion and `..` relative to the source group's cwd, so
// the common case (merge a sub-dir project into its parent) reads as
// `:consolidate ..` when the cursor is on the sub-dir group.
func (v *SessionsView) RequestConsolidate(target string) (tea.Cmd, error) {
	g := v.CursorGroup()
	if g == nil {
		return nil, fmt.Errorf(":consolidate needs a project row (cursor on a group in :sessions view)")
	}
	if g.LiveSessions > 0 {
		return nil, fmt.Errorf("project has %d live session(s) — close them before consolidating", g.LiveSessions)
	}
	abs, err := resolveTargetCwd(target, g.Path)
	if err != nil {
		return nil, err
	}
	if abs == g.Path {
		return nil, fmt.Errorf("target is the same as the source (%s)", abs)
	}
	v.pendingConsolidate = &consolidatePending{
		source: *g,
		target: abs,
		count:  len(g.Sessions),
	}
	v.mode = modeConfirmConsolidate
	return nil, nil
}

// exitMove leaves the move flow entirely, dropping any pending state.
func (v *SessionsView) exitMove() {
	v.mode = modeDetail
	v.pendingMoveSession = nil
	v.pendingMoveDest = ""
	v.moveBrowserDir = ""
	v.moveEntries = nil
	v.moveCreateMode = false
	v.moveCreate.Reset()
	v.cursorMoveName = ""
}

func (v *SessionsView) handleMoveCreateKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		v.moveCreateMode = false
		v.moveCreate.Reset()
		return nil
	case "enter":
		return v.commitMoveCreate()
	case "backspace":
		if v.moveCreate.Value() == "" {
			v.moveCreateMode = false
			return nil
		}
	}
	fitLine(&v.moveCreate, v.width-lipgloss.Width(moveCreateLabel()))
	var cmd tea.Cmd
	v.moveCreate, cmd = v.moveCreate.Update(k)
	return cmd
}

// moveCreateLabel is the footer label of the new-folder field.
func moveCreateLabel() string {
	return lipgloss.NewStyle().Bold(true).Foreground(theme.Prompt).Render("new folder: ")
}

func (v *SessionsView) commitMoveCreate() tea.Cmd {
	name := strings.TrimSpace(v.moveCreate.Value())
	v.moveCreateMode = false
	v.moveCreate.Reset()
	if name == "" {
		v.Warn("folder name is empty")
		return nil
	}
	if strings.ContainsAny(name, "/\x00") {
		v.Warn("folder name contains invalid characters")
		return nil
	}
	target := filepath.Join(v.moveBrowserDir, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		v.Error("create folder failed: " + err.Error())
		return nil
	}
	v.Info("created " + pathutil.Display(target))
	v.cursorMoveName = name
	v.refreshing = true
	return tea.Batch(loadMoveDirCmd(v.moveBrowserDir), spinnerTickCmd())
}

func (v *SessionsView) handleMoveEnter() tea.Cmd {
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.moveRowItems) {
		return nil
	}
	item := v.moveRowItems[idx]
	switch item.kind {
	case moveRowUp:
		return v.moveGoUp()
	case moveRowUseCurrent:
		// Branch on which flow triggered the picker.
		if v.moveSelectingNewBase {
			v.newBase = v.moveBrowserDir
			v.moveSelectingNewBase = false
			v.mode = modeNew
			// Re-enter the location-confirm step with the freshly
			// picked base so the user reconfirms before advancing
			// to the description prompt (and isn't dropped back
			// into name typing with their name still in the buffer).
			if strings.TrimSpace(v.newName.Value()) != "" {
				v.newAskingLocation = true
			}
			return nil
		}
		v.pendingMoveDest = v.moveBrowserDir
		v.mode = modeConfirmMove
		return nil
	case moveRowDir:
		v.cursorMoveName = ""
		return loadMoveDirCmd(item.entry.Path)
	}
	return nil
}

func consolidateCmd(g domain.Group, target string) tea.Cmd {
	return func() tea.Msg {
		moved, err := mover.ConsolidateGroup(g, target)
		return consolidateResultMsg{
			source: g.Path,
			target: target,
			moved:  moved,
			total:  len(g.Sessions),
			err:    err,
		}
	}
}

type consolidateResultMsg struct {
	source string
	target string
	moved  int
	total  int
	err    error
}

func (v *SessionsView) moveGoUp() tea.Cmd {
	parent, ok := parentWithinHome(v.moveBrowserDir)
	if !ok {
		return nil // at the $HOME ceiling (or outside the home tree)
	}
	// Land the cursor on the dir we just came from so it's easy to step back in.
	v.cursorMoveName = filepath.Base(v.moveBrowserDir)
	return loadMoveDirCmd(parent)
}

func (v *SessionsView) renderConfirmMoveCard() string {
	s := v.pendingMoveSession
	if s == nil {
		return "(no session pending)"
	}
	dest := v.pendingMoveDest
	newEncoded := mover.EncodeCwd(dest)
	rows := []string{
		cardWarn.Render("Confirm move"),
		labelLine("Session:", displayTitle(*s)),
		labelLine("Source cwd:", pathutil.Display(s.Cwd)),
		labelLine("Destination:", pathutil.Display(dest)),
		labelLine("Transcript:", pathutil.Display(s.FilePath)),
		"",
		cardValue.Render("Will:"),
		cardValue.Render("  • Rewrite cwd field in every transcript entry"),
		cardValue.Render("  • Move JSONL to ~/.claude/projects/" + newEncoded + "/" + s.ID + ".jsonl"),
		cardValue.Render("  • Leave the source intact only if the rewrite fails"),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmConsolidateCard() string {
	p := v.pendingConsolidate
	if p == nil {
		return "(no consolidation pending)"
	}
	newEncoded := mover.EncodeCwd(p.target)
	srcEncoded := mover.EncodeCwd(p.source.Path)
	rows := []string{
		cardWarn.Render("Confirm consolidate"),
		labelLine("Source project:", pathutil.Display(p.source.Path)),
		labelLine("Target project:", pathutil.Display(p.target)),
		labelLine("Sessions to move:", fmt.Sprintf("%d", p.count)),
		"",
		cardValue.Render("Will:"),
		cardValue.Render(fmt.Sprintf("  • Move %d JSONL files to ~/.claude/projects/%s/", p.count, newEncoded)),
		cardValue.Render("  • Rewrite the cwd field of every transcript entry to the target"),
		cardValue.Render(fmt.Sprintf("  • Remove the source dir ~/.claude/projects/%s/ if it ends up empty", srcEncoded)),
		"",
		cardValue.Render("This is irreversible without :trash restore per session."),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func moveColumns(termWidth int) []table.Column {
	// Account for the floating border + horizontal padding around the table
	// (2 border chars + 2 padding chars = 4) plus a small safety margin.
	w := termWidth - 8
	if w < 40 {
		w = 40
	}
	if w > 120 {
		w = 120
	}
	return []table.Column{
		{Title: "NAME", Width: w},
	}
}

func (v *SessionsView) moveRows() []table.Row {
	// Build the row model first (single source of truth shared with Enter
	// dispatch and cursor capture/restore), then derive the table rows.
	items := make([]moveRowItem, 0, len(v.moveEntries)+2)
	if _, ok := parentWithinHome(v.moveBrowserDir); ok {
		items = append(items, moveRowItem{kind: moveRowUp})
	}
	items = append(items, moveRowItem{kind: moveRowUseCurrent})
	for _, e := range v.moveEntries {
		items = append(items, moveRowItem{kind: moveRowDir, entry: e})
	}
	v.moveRowItems = items

	rows := make([]table.Row, 0, len(items))
	for _, it := range items {
		switch it.kind {
		case moveRowUp:
			rows = append(rows, table.Row{moveParentRow})
		case moveRowUseCurrent:
			rows = append(rows, table.Row{moveSelectCurrentRow})
		case moveRowDir:
			rows = append(rows, table.Row{it.entry.Name + "/"})
		}
	}
	return rows
}

// clampToHome keeps a picker start directory within the navigable zone.
// If dir is an ancestor of $HOME (e.g. /home, /), it's clamped down to
// $HOME so the picker never opens above the ceiling. Dirs inside home, or
// lateral to it (e.g. /opt/foo for an out-of-home project), are kept.
func clampToHome(dir string) string {
	home := pathutil.Home()
	if home == "" || dir == home {
		return dir
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(dir, home+sep) {
		return dir // inside home
	}
	if dir == sep || strings.HasPrefix(home, dir+sep) {
		return home // dir is an ancestor of home → clamp down
	}
	return dir // lateral / outside, leave it
}

// parentWithinHome returns the parent of dir and whether navigating to it
// is allowed. The picker is ceilinged at $HOME: you can walk up while
// strictly inside home, but home itself is the top. Dirs outside home
// (rare — a project under /opt, /srv) can't navigate up either, which
// keeps the picker scoped to the user's home tree.
func parentWithinHome(dir string) (string, bool) {
	home := pathutil.Home()
	if home == "" {
		parent := filepath.Dir(dir)
		return parent, parent != dir
	}
	if dir == home {
		return "", false
	}
	parent := filepath.Dir(dir)
	if parent == home || strings.HasPrefix(parent, home+string(filepath.Separator)) {
		return parent, true
	}
	return "", false
}

func loadMoveDirCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		entries, err := listMoveDir(dir)
		return moveDirLoadedMsg{dir: dir, entries: entries, err: err}
	}
}

// listMoveDir returns the visible subdirectories of dir, sorted alphabetically.
// Hidden entries (starting with '.') are filtered out to keep the picker
// scoped to typical project locations.
func listMoveDir(dir string) ([]moveEntry, error) {
	rawEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []moveEntry
	for _, e := range rawEntries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirs = append(dirs, moveEntry{
			Name: e.Name(),
			Path: filepath.Join(dir, e.Name()),
		})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	return dirs, nil
}

func moveSessionCmd(s domain.SessionSummary, newCwd string) tea.Cmd {
	return func() tea.Msg {
		newPath, err := mover.Move(s, newCwd)
		return moveResultMsg{sessionID: s.ID, newPath: newPath, err: err}
	}
}
