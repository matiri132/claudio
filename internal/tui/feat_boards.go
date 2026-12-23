package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/boards"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/procs"
	"github.com/matiri132/claudio/internal/terminal"
	"github.com/matiri132/claudio/internal/tui/theme"
	"github.com/matiri132/claudio/internal/wm"
)

// Boards: sets of sessions and the layout of their windows
// (internal/boards). Every few minutes claudio reads the screen: a
// workspace with [boards] min_sessions claudio sessions or more and
// nothing else becomes an
// auto board, and every open board follows its sessions. The activity
// panel shows them as cards beside each project they touch; w there saves
// one so it stays listed. b opens the board list, where a board is
// suspended (its windows close and its sessions end) and resumed later on
// a new, empty workspace with the same layout.

// boardsState is what the feature knows between refreshes. Background
// commands and the refresh observer write it; the panel and the board
// list read it while drawing.
type boardsState struct {
	mu       sync.Mutex
	list     []boards.Board
	loaded   bool
	busy     bool      // an automatic save is running
	lastSave time.Time // when the last automatic save started
	groups   []domain.Group
}

var boardsSt = &boardsState{}

// The outside world, replaced in tests.
var (
	boardsNow    = time.Now
	boardsSpawn  = terminal.Spawn
	boardsLive   = liveSessionPIDs
	boardsSignal = func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }
	boardsSleep  = time.Sleep
	// boardsObserving turns the refresh observer on; the tests of other
	// features turn it off so it does not read their fake window manager.
	boardsObserving = true
)

type boardsView struct {
	list     []boards.Board
	sessions map[string]domain.SessionSummary
}

func (st *boardsState) view() boardsView {
	st.mu.Lock()
	defer st.mu.Unlock()
	v := boardsView{list: boards.Sorted(st.list), sessions: map[string]domain.SessionSummary{}}
	for _, g := range st.groups {
		for _, s := range g.Sessions {
			v.sessions[s.ID] = s
		}
	}
	return v
}

func (st *boardsState) setList(list []boards.Board) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.list, st.loaded = list, true
}

// hold keeps the automatic save from starting while a command closes a
// board's windows: halfway through, the sessions still on the workspace
// would look like a new board. It returns the function that lets it run
// again.
func (st *boardsState) hold() func() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.busy {
		return func() {}
	}
	st.busy = true
	return func() {
		st.mu.Lock()
		st.busy = false
		st.mu.Unlock()
	}
}

func (st *boardsState) currentGroups() []domain.Group {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.groups
}

// observe runs after every refresh: it keeps the sessions for the board
// commands and starts the automatic save when it is due.
func (st *boardsState) observe(cfg config.Config, groups []domain.Group) tea.Cmd {
	// No sessions means the list failed to load, not that nothing is
	// open: saving then would close every board.
	if !boardsObserving || len(groups) == 0 {
		return nil
	}
	every := cfg.Boards.AutosaveEvery()
	now := boardsNow()
	st.mu.Lock()
	st.groups = groups
	due := every > 0 && !st.busy && (st.lastSave.IsZero() || now.Sub(st.lastSave) >= every)
	load := !due && !st.loaded
	if due {
		st.busy, st.lastSave = true, now
	}
	st.mu.Unlock()
	switch {
	case due:
		return st.autosaveCmd(cfg, groups)
	case load:
		return func() tea.Msg {
			list, err := boards.Load()
			if err != nil {
				return ResultMsg{Warn: "boards: " + err.Error()}
			}
			st.setList(list)
			return PanelsChangedMsg{}
		}
	}
	return nil
}

func (st *boardsState) autosaveCmd(cfg config.Config, groups []domain.Group) tea.Cmd {
	return func() tea.Msg {
		defer func() {
			st.mu.Lock()
			st.busy = false
			st.mu.Unlock()
		}()
		seen, err := boards.Observe(wm.Detect(focusEnv()), sessionLookup(groups))
		if err != nil {
			// Not i3, or i3 did not answer: what is on screen is unknown,
			// so no board is closed. The list is still shown.
			list, lerr := boards.Load()
			if lerr != nil {
				return ResultMsg{Warn: "boards: " + lerr.Error()}
			}
			st.setList(list)
			return PanelsChangedMsg{}
		}
		now, pol := boardsNow(), boardsPolicy(cfg)
		list, err := boards.Update(func(b []boards.Board) []boards.Board { return boards.Reconcile(b, seen, now, pol) })
		if err != nil {
			return ResultMsg{Warn: "boards not saved: " + err.Error()}
		}
		st.setList(list)
		return PanelsChangedMsg{}
	}
}

// boardsPolicy is what [boards] in the config says about finding and
// forgetting boards.
func boardsPolicy(cfg config.Config) boards.Policy {
	return boards.Policy{MinSessions: cfg.Boards.MinSessionsForBoard(), KeepAuto: cfg.Boards.AutoExpireAfter()}
}

// sessionLookup tells boards.Observe the project of each session.
func sessionLookup(groups []domain.Group) func(id string) (boards.Session, bool) {
	meta, _ := metadata.Load()
	index := map[string]boards.Session{}
	for _, g := range groups {
		name := pathutil.FriendlyName(g.Path)
		if meta != nil {
			name = meta.DisplayName(g.Path, name)
		}
		for _, s := range g.Sessions {
			cwd := s.Cwd
			if cwd == "" {
				cwd = s.DisplayPath()
			}
			index[s.ID] = boards.Session{Project: g.Path, Name: name, Cwd: cwd, Title: displayTitle(s)}
		}
	}
	return func(id string) (boards.Session, bool) {
		s, ok := index[id]
		return s, ok
	}
}

// liveSessionPIDs is the pid of every claude process that names its
// session.
func liveSessionPIDs() (map[string]int, error) {
	live, err := procs.FindLiveProcesses()
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, p := range live {
		if p.SessionID != "" {
			out[p.SessionID] = p.PID
		}
	}
	return out, nil
}

func boardsDeps(cfg config.Config, m wm.Manager, name string) boards.Deps {
	sessions := boardsSt.view().sessions
	return boards.Deps{
		WM:     m,
		Live:   boardsLive,
		Signal: boardsSignal,
		Sleep:  boardsSleep,
		Spawn: func(mb boards.Member) error {
			title := mb.Title
			if s, ok := sessions[mb.ID]; ok {
				title = displayTitle(s)
			}
			o := launch.Options{Cwd: mb.Cwd, SessionID: mb.ID, Title: title}
			if cfg.Terminal.LabelsWindows() {
				o.WindowTitle = wm.Label(name, title, mb.ID)
			}
			return boardsSpawn(cfg, o)
		},
	}
}

// suspendBoardCmd takes what is on the board's workspace, marks the board
// suspended so no automatic save touches it, closes its windows and waits
// for its sessions to end. An auto board is saved too: suspending says the
// user means to come back to it, so it must not be forgotten meanwhile.
func suspendBoardCmd(cfg config.Config, id string) tea.Cmd {
	groups := boardsSt.currentGroups()
	return func() tea.Msg {
		if msg, off := offAtTryLevel("suspend"); off {
			return msg
		}
		defer boardsSt.hold()()
		m := wm.Detect(focusEnv())
		seen, err := boards.Observe(m, sessionLookup(groups))
		if err != nil {
			return ResultMsg{Err: "cannot suspend: " + err.Error()}
		}
		now, pol := boardsNow(), boardsPolicy(cfg)
		var board boards.Board
		var refuse string
		var saved bool
		list, err := boards.Update(func(list []boards.Board) []boards.Board {
			b, ok := boards.Find(list, id)
			switch {
			case !ok:
				refuse = "that board is gone"
				return list
			case b.Frozen():
				refuse = b.Name + " is " + string(b.State) + " already"
				return list
			}
			name := b.Name
			list = boards.Reconcile(list, seen, now, pol)
			if b, ok = boards.Find(list, id); !ok || b.State != boards.Open || len(b.Members) == 0 {
				refuse = "no window of " + name + " is open"
				return list
			}
			board, saved = b, !b.IsSaved()
			if saved {
				list = boards.SetKind(list, id, boards.Saved)
			}
			return boards.SetState(list, id, boards.Suspended, now)
		})
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list)
		if refuse != "" {
			return ResultMsg{Warn: refuse}
		}
		r, _ := boards.Suspend(boardsDeps(cfg, m, board.Label()), board)
		msg := fmt.Sprintf("suspended %s: %d of %d windows closed", board.Name, r.Closed, len(board.Members))
		if len(r.Running) > 0 {
			msg += fmt.Sprintf("; %d sessions still running (%s)", len(r.Running), shortIDs(r.Running))
		} else {
			msg += ", sessions ended"
		}
		if saved {
			msg += "; saved, so it is kept until you resume or forget it"
		}
		if len(r.Running) > 0 {
			return ResultMsg{Warn: msg, Reload: true}
		}
		return ResultMsg{Info: msg, Reload: true}
	}
}

// offAtTryLevel refuses what closes windows at make try levels 1 and 2:
// they promise that real data is only read, but the window manager and
// the processes are the real ones.
func offAtTryLevel(what string) (ResultMsg, bool) {
	if lvl := os.Getenv("CLAUDIO_TRY_LEVEL"); lvl == "1" || lvl == "2" {
		return ResultMsg{Warn: what + " is off at try level " + lvl + ": it would close real windows and end real sessions (use level 3)"}, true
	}
	return ResultMsg{}, false
}

// closeAndDeleteBoardCmd closes the windows of the board's sessions that
// are open, wherever they are, waits for those sessions to end and then
// forgets the board: D in the activity panel. The conversations are kept.
func closeAndDeleteBoardCmd(cfg config.Config, id string) tea.Cmd {
	groups := boardsSt.currentGroups()
	return func() tea.Msg {
		if msg, off := offAtTryLevel("delete"); off {
			return msg
		}
		defer boardsSt.hold()()
		m := wm.Detect(focusEnv())
		seen, err := boards.Observe(m, sessionLookup(groups))
		if err != nil {
			return ResultMsg{Err: "cannot close the board's windows: " + err.Error() + " (x in the board list forgets it without closing them)"}
		}
		now, pol := boardsNow(), boardsPolicy(cfg)
		var board boards.Board
		var found bool
		// Take the board as it is on screen now, so a session that joined
		// it since the last save is closed too, and freeze it so no
		// automatic save changes it while its windows close.
		list, err := boards.Update(func(l []boards.Board) []boards.Board {
			l = boards.Reconcile(l, seen, now, pol)
			if board, found = boards.Find(l, id); !found {
				return l
			}
			return boards.SetState(l, id, boards.Suspended, now)
		})
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list)
		if !found {
			return ResultMsg{Warn: "that board is gone"}
		}
		r, _ := boards.Suspend(boardsDeps(cfg, m, board.Label()), board)
		if list, err = boards.Update(func(l []boards.Board) []boards.Board { return boards.Delete(l, id) }); err != nil {
			return ResultMsg{Err: "windows closed, but the board is still listed: " + err.Error(), Reload: true}
		}
		boardsSt.setList(list)
		msg := "deleted board " + board.Name
		switch {
		case len(r.Running) > 0:
			return ResultMsg{Warn: msg + fmt.Sprintf(": %s closed; %d sessions still running (%s)",
				plural(r.Closed, "window", "windows"), len(r.Running), shortIDs(r.Running)), Reload: true}
		case r.Closed > 0:
			msg += fmt.Sprintf(": %s closed, sessions ended; the conversations are kept", plural(r.Closed, "window", "windows"))
		default:
			msg += "; none of its sessions was open"
		}
		return ResultMsg{Info: msg, Reload: true}
	}
}

// resumeBoardCmd opens the board's sessions that are not running on a new,
// empty workspace with the saved layout.
func resumeBoardCmd(cfg config.Config, id string) tea.Cmd {
	return func() tea.Msg {
		list, err := boards.Load()
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		b, ok := boards.Find(list, id)
		if !ok {
			return ResultMsg{Warn: "that board is gone"}
		}
		m := wm.Detect(focusEnv())
		r, err := boards.Resume(boardsDeps(cfg, m, b.Label()), b)
		if err != nil {
			return ResultMsg{Err: "cannot resume " + b.Name + ": " + err.Error()}
		}
		if r.Opened == 0 && len(r.Failed) == 0 {
			if len(b.Members) > 0 {
				_ = m.Focus(b.Members[0].Window())
			}
			return ResultMsg{Info: b.Name + ": every session is open already"}
		}
		now := boardsNow()
		if list, err = boards.Update(func(l []boards.Board) []boards.Board {
			return boards.SetState(l, id, boards.Open, now)
		}); err == nil {
			boardsSt.setList(list)
		}
		where := "where the window manager puts them"
		if len(r.Workspaces) > 0 {
			where = "on workspace " + strings.Join(r.Workspaces, ", ")
		}
		msg := fmt.Sprintf("resumed %s: %d sessions %s", b.Name, r.Opened, where)
		switch {
		case len(r.Failed) > 0:
			var ids []string
			for id := range r.Failed {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			return ResultMsg{Warn: msg + fmt.Sprintf("; %d could not open (%s): %v", len(ids), shortIDs(ids), r.Failed[ids[0]]), Reload: true}
		case r.LayoutErr != nil:
			return ResultMsg{Warn: msg + "; layout not restored: " + r.LayoutErr.Error(), Reload: true}
		}
		return ResultMsg{Info: msg, Reload: true}
	}
}

// setKindCmd saves the board, or lets a saved one go back to auto.
func setKindCmd(cfg config.Config, id string, kind boards.Kind) tea.Cmd {
	return func() tea.Msg {
		var b boards.Board
		var ok bool
		list, err := boards.Update(func(l []boards.Board) []boards.Board {
			if b, ok = boards.Find(l, id); !ok {
				return l
			}
			return boards.SetKind(l, id, kind)
		})
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list)
		switch {
		case !ok:
			return ResultMsg{Warn: "that board is gone"}
		case kind == boards.Saved:
			return ResultMsg{Info: "saved " + b.Name + ": it stays in the activity panel until you forget it (x in the board list)"}
		}
		return ResultMsg{Info: b.Name + " is an auto board again: " + autoFate(cfg)}
	}
}

// toggleSavedCmd is w on a board: save it, or let a saved one go.
func toggleSavedCmd(cfg config.Config, id string) tea.Cmd {
	b, ok := boards.Find(boardsSt.view().list, id)
	if ok && b.IsSaved() {
		return setKindCmd(cfg, id, boards.Auto)
	}
	return setKindCmd(cfg, id, boards.Saved)
}

func renameBoardCmd(id, name string) tea.Cmd {
	name = strings.TrimSpace(name)
	return func() tea.Msg {
		var old boards.Board
		var refuse string
		list, err := boards.Update(func(l []boards.Board) []boards.Board {
			b, ok := boards.Find(l, id)
			if !ok {
				refuse = "that board is gone"
				return l
			}
			if other, taken := boards.FindByName(l, name); taken && other.ID != id {
				refuse = "another board is named " + other.Name
				return l
			}
			old = b
			return boards.Rename(l, id, name)
		})
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list)
		if refuse != "" {
			return ResultMsg{Warn: refuse}
		}
		msg := "renamed " + old.Name + " to " + name
		if !old.IsSaved() {
			msg += " and saved it, so the name stays"
		}
		return ResultMsg{Info: msg}
	}
}

func deleteBoardCmd(id string) tea.Cmd {
	return func() tea.Msg {
		b, _ := boards.Find(boardsSt.view().list, id)
		list, err := boards.Update(func(l []boards.Board) []boards.Board { return boards.Delete(l, id) })
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list)
		return ResultMsg{Info: "board " + b.Name + " forgotten; its sessions are untouched"}
	}
}

func shortIDs(ids []string) string {
	var out []string
	for _, id := range ids {
		out = append(out, truncate(id, 8))
	}
	return strings.Join(out, " ")
}

func wsList(b boards.Board) string {
	ws := b.Workspaces()
	switch len(ws) {
	case 0:
		return "no workspace"
	case 1:
		return "ws " + ws[0]
	}
	return "ws " + strings.Join(ws, ", ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

var (
	boardTitleStyle  = lipgloss.NewStyle().Foreground(theme.Working).Bold(true)
	boardOpenStyle   = lipgloss.NewStyle().Foreground(theme.Live)
	boardPausedStyle = lipgloss.NewStyle().Foreground(theme.Warn)
	boardFaint       = lipgloss.NewStyle().Faint(true)
	boardCursorStyle = lipgloss.NewStyle().Foreground(theme.SelectedFg).Background(theme.SelectedBg).Bold(true)
)

const (
	boardOpenGlyph      = "●"
	boardSuspendedGlyph = "‖"
	boardClosedGlyph    = "○"
)

func boardGlyph(st boards.State) string {
	switch st {
	case boards.Open:
		return boardOpenStyle.Render(boardOpenGlyph)
	case boards.Suspended:
		return boardPausedStyle.Render(boardSuspendedGlyph)
	}
	return boardFaint.Render(boardClosedGlyph)
}

// kindText is how the list and the cards name a board's kind.
func kindText(b boards.Board) string {
	if b.IsSaved() {
		return "saved"
	}
	return "auto"
}

// boardRow is one board on one line: state, name, kind, where its windows
// are, how many sessions, and since when.
func boardRow(b boards.Board, width int) string {
	when := boardsNow().Sub(b.Since)
	age := string(b.State) + " " + humanAge(when) + " ago"
	if b.State == boards.Open {
		age = "saved " + humanAge(boardsNow().Sub(b.SavedAt)) + " ago"
	}
	count := plural(len(b.Members), "session", "sessions")
	const nameW, stateW, kindW, wsW, countW = 22, 10, 6, 14, 12
	fixed := 2 + stateW + kindW + wsW + countW
	name := ansi.Truncate(b.Name, maxInt(4, minInt(nameW, width-fixed-len(age)-1)), "…")
	kind := boardFaint.Render(kindText(b))
	if b.IsSaved() {
		kind = boardTitleStyle.Render(kindText(b))
	}
	left := fmt.Sprintf("%s %s %s %s %s %s",
		boardGlyph(b.State),
		padRightVisual(name, nameW),
		padRightVisual(string(b.State), stateW),
		padRightVisual(kind, kindW),
		padRightVisual(ansi.Truncate(wsList(b), wsW-1, "…"), wsW),
		padRightVisual(count, countW))
	gap := width - lipgloss.Width(left) - lipgloss.Width(age)
	if gap < 1 {
		return ansi.Truncate(left, width, "")
	}
	return left + strings.Repeat(" ", gap) + boardFaint.Render(age)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// activityBoards lists the boards for the activity panel of the home
// screen: a card beside each project the board touches. It reads the
// boards kept in memory.
func activityBoards() ([]activity.Board, error) {
	v := boardsSt.view()
	out := make([]activity.Board, 0, len(v.list))
	for _, b := range v.list {
		note := plural(len(b.Members), "session", "sessions")
		if ws := wsList(b); ws != "" {
			note = ws + " · " + note
		}
		out = append(out, activity.Board{
			ID:         b.ID,
			Name:       b.Name,
			Projects:   b.Projects(),
			Sessions:   len(b.Members),
			SessionIDs: memberIDs(b),
			Saved:      b.IsSaved(),
			SavedAt:    b.SavedAt,
			State:      string(b.State),
			Since:      b.Since,
			Workspaces: b.Workspaces(),
			Note:       note,
		})
	}
	return out, nil
}

func memberIDs(b boards.Board) []string {
	out := make([]string, 0, len(b.Members))
	for _, m := range b.Members {
		out = append(out, m.ID)
	}
	return out
}

// boardsOverlay is the list of every board with the sessions of the one
// under the cursor.
type boardsOverlay struct {
	cfg     config.Config
	cursor  int
	id      string // board under the cursor, kept across refreshes
	confirm string // "suspend", "forget" or "delete" while asking
}

func newBoardsOverlay(cfg config.Config, id, confirm string) *boardsOverlay {
	return &boardsOverlay{cfg: cfg, id: id, confirm: confirm}
}

func (o *boardsOverlay) Title() string { return ":board" }
func (o *boardsOverlay) Init() tea.Cmd { return nil }

// current places the cursor on o.id when it is still listed. A question
// about a board that is gone is dropped, so "y" never lands on the board
// that took its place.
func (o *boardsOverlay) current(list []boards.Board) (boards.Board, bool) {
	found := false
	for i, b := range list {
		if b.ID == o.id {
			o.cursor, found = i, true
		}
	}
	if !found && o.id != "" {
		o.confirm = ""
	}
	if len(list) == 0 {
		return boards.Board{}, false
	}
	o.cursor = maxInt(0, minInt(o.cursor, len(list)-1))
	o.id = list[o.cursor].ID
	return list[o.cursor], true
}

func (o *boardsOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return o, nil
	}
	v := boardsSt.view()
	b, has := o.current(v.list)
	if o.confirm != "" {
		switch k.String() {
		case "y":
			what := o.confirm
			o.confirm = ""
			if !has {
				return o, nil
			}
			switch what {
			case "suspend":
				return o, suspendBoardCmd(o.cfg, b.ID)
			case "delete":
				return o, closeAndDeleteBoardCmd(o.cfg, b.ID)
			}
			return o, deleteBoardCmd(b.ID)
		case "n", "esc":
			o.confirm = ""
		}
		return o, nil
	}
	switch k.String() {
	case "esc", "q", "h", "backspace":
		return nil, nil
	case "j", "down":
		if o.cursor < len(v.list)-1 {
			o.cursor++
			o.id = v.list[o.cursor].ID
		}
	case "k", "up":
		if o.cursor > 0 {
			o.cursor--
			o.id = v.list[o.cursor].ID
		}
	case "enter", "l", "R":
		if has {
			return o, resumeBoardCmd(o.cfg, b.ID)
		}
	case "S":
		if has {
			o.confirm = "suspend"
		}
	case "w":
		if has {
			return o, toggleSavedCmd(o.cfg, b.ID)
		}
	case "x":
		if has {
			o.confirm = "forget"
		}
	case "D":
		if has {
			o.confirm = "delete"
		}
	}
	return o, nil
}

func (o *boardsOverlay) View(width, height int) string {
	v := boardsSt.view()
	b, has := o.current(v.list)
	if !has {
		every := o.cfg.Boards.AutosaveEvery()
		if every == 0 {
			return "\n  No boards. The automatic save is off ([boards] autosave in the config),\n  so claudio does not look for them."
		}
		return fmt.Sprintf("\n  No boards yet. Every %s claudio looks at your workspaces: one that holds %s\n  and nothing else becomes a board ([boards] min_sessions).", every, minSessionsText(o.cfg))
	}
	inner := maxInt(40, width-4)
	lines := []string{""}
	for i, x := range v.list {
		row := boardRow(x, inner)
		if i == o.cursor {
			row = boardCursorStyle.Render("▸") + " " + row
		} else {
			row = "  " + row
		}
		lines = append(lines, row)
	}
	var projects []string
	names := map[string]string{}
	for _, m := range b.Members {
		if m.ProjectName != "" {
			names[m.Project] = m.ProjectName
		}
	}
	for _, p := range b.Projects() {
		n := names[p]
		if n == "" {
			n = pathutil.FriendlyName(p)
		}
		projects = append(projects, n)
	}
	about := "  " + kindText(b)
	if len(projects) > 0 {
		about += " · " + strings.Join(projects, ", ")
	}
	lines = append(lines, "", "  "+boardTitleStyle.Render(b.Name)+boardFaint.Render(about))
	working, live := 0, 0
	for _, m := range b.Members {
		s, known := v.sessions[m.ID]
		glyph := idleDot
		switch {
		case known && (s.Status == domain.StatusWorking || s.Status == domain.StatusWaiting):
			glyph = statusGlyph(s.Status)
			working++
			live++
		case known && s.Live:
			glyph = liveDot
			live++
		}
		title := m.Title
		if known {
			title = displayTitle(s)
		}
		ws := m.Workspace
		if ws == "" {
			ws = "—"
		}
		project := ansi.Truncate(m.ProjectName, 16, "…")
		lines = append(lines, fmt.Sprintf("    %s %s  %s  %s", glyph, padRightVisual(ansi.Truncate(ws, 12, "…"), 12),
			padRightVisual(project, 16), ansi.Truncate(title, maxInt(10, inner-38), "…")))
	}
	if !b.IsSaved() {
		lines = append(lines, "", boardFaint.Render("  auto: "+autoFate(o.cfg)+"; w saves it."))
	}
	// The sessions whose windows a delete closes: every member of an open
	// board, the running ones of another.
	open := live
	if b.State == boards.Open {
		open = len(b.Members)
	}
	switch o.confirm {
	case "suspend":
		warn := fmt.Sprintf("Suspend %s? Closes %s and ends their sessions; the conversations are kept.", b.Name, plural(len(b.Members), "window", "windows"))
		if working > 0 {
			warn += fmt.Sprintf(" %s working or waiting and will lose the turn in progress.", plural(working, "session is", "sessions are"))
		}
		lines = append(lines, "", "  "+cardWarn.Render(warn+" [y/n]"))
	case "forget":
		lines = append(lines, "", "  "+cardWarn.Render(fmt.Sprintf("Forget the board %s? Its sessions and windows are not touched. [y/n]", b.Name)))
	case "delete":
		warn := fmt.Sprintf("Delete the board %s? None of its sessions is open, so no window closes.", b.Name)
		if open > 0 {
			warn = fmt.Sprintf("Delete the board %s? Closes %s of its sessions and ends them; the conversations are kept.", b.Name, plural(open, "window", "windows"))
			if working > 0 {
				warn += fmt.Sprintf(" %s working or waiting and will lose the turn in progress.", plural(working, "session is", "sessions are"))
			}
		}
		lines = append(lines, "", "  "+cardWarn.Render(warn+" [y/n]"))
	}
	return strings.Join(lines, "\n")
}

// autoFate says what becomes of an auto board, after [boards] auto_expire.
func autoFate(cfg config.Config) string {
	if d := cfg.Boards.AutoExpireAfter(); d > 0 {
		return "it is forgotten " + spanShort(d) + " after it is closed or suspended"
	}
	return "it keeps its automatic name, and is never forgotten ([boards] auto_expire = 0)"
}

// minSessionsText is "a claudio session" or "2 or more claudio sessions".
func minSessionsText(cfg config.Config) string {
	if n := cfg.Boards.MinSessionsForBoard(); n > 1 {
		return fmt.Sprintf("%d or more claudio sessions", n)
	}
	return "a claudio session"
}

func (o *boardsOverlay) HelpLine() string {
	if o.confirm != "" {
		return hintLine(ScopeConfirm)
	}
	return hintLine(ScopeBoards)
}

// boardTarget is the board a :board command acts on: the one named, else
// the one under the cursor of the board list or the activity panel, else
// the one that holds the session under the cursor, else the only board of
// the project under the cursor.
func boardTarget(a *App, name string) (boards.Board, error) {
	list := boardsSt.view().list
	if name = strings.TrimSpace(name); name != "" {
		if b, ok := boards.FindByName(list, name); ok {
			return b, nil
		}
		return boards.Board{}, fmt.Errorf("no board named %q", name)
	}
	if o, ok := a.Overlay().(*boardsOverlay); ok {
		if b, ok := boards.Find(list, o.id); ok {
			return b, nil
		}
	}
	v := a.Sessions()
	if it := v.activityCursor(); it != nil {
		if it.entry.Board != nil {
			if b, ok := boards.Find(list, it.entry.Board.ID); ok {
				return b, nil
			}
		}
		if it.entry.Session != nil {
			if b, ok := boards.Holding(list, it.entry.Session.ID); ok {
				return b, nil
			}
		}
	}
	if s := v.CursorSession(); s != nil {
		if b, ok := boards.Holding(list, s.ID); ok {
			return b, nil
		}
	}
	if g := v.CursorGroup(); g != nil {
		var found []boards.Board
		for _, b := range list {
			for _, p := range b.Projects() {
				if p == g.Path {
					found = append(found, b)
					break
				}
			}
		}
		switch len(found) {
		case 1:
			return found[0], nil
		case 0:
			return boards.Board{}, fmt.Errorf("no board holds sessions of %s", pathutil.FriendlyName(g.Path))
		}
		return boards.Board{}, fmt.Errorf("%d boards hold sessions of %s: name one, :board <verb> <name>", len(found), pathutil.FriendlyName(g.Path))
	}
	return boards.Board{}, fmt.Errorf("put the cursor on a board in the activity panel, or name it: :board <verb> <name>")
}

func init() {
	RegisterKeys(ScopeBoards,
		Binding{Keys: "↵", Hint: "resume / focus", Help: "resume the board on a new workspace, or focus it when open (also l, R)"},
		Binding{Keys: "S", Hint: "suspend", Help: "close the board's windows and end its sessions, after asking", Danger: true},
		Binding{Keys: "w", Hint: "save / unsave", Help: "save the board so it stays listed, or make it auto again"},
		Binding{Keys: "x", Hint: "forget", Help: "drop the board from the list; its windows stay"},
		Binding{Keys: "D", Hint: "close & delete", Help: "close the board's windows, end its sessions and delete it, after asking", Danger: true},
		Binding{Keys: "↑↓/jk", Help: "move"},
		Binding{Keys: "esc", Hint: "back", Help: "close (also q, h)"},
	)
	RegisterLoadedObserver(boardsSt.observe)
	RegisterBoards(BoardHooks{
		List: activityBoards,
		Open: func(a *App, b activity.Board) tea.Cmd {
			return a.OpenOverlay(newBoardsOverlay(a.Config(), b.ID, ""))
		},
		ToggleSaved: func(a *App, b activity.Board) tea.Cmd { return toggleSavedCmd(a.Config(), b.ID) },
		Delete: func(a *App, b activity.Board) tea.Cmd {
			return a.OpenOverlay(newBoardsOverlay(a.Config(), b.ID, "delete"))
		},
	})
	RegisterCommand(Command{
		Names:   []string{"board", "boards"},
		Usage:   ":board [verb]",
		Help:    "sessions sharing a workspace, with their layout (suspend, resume, save, unsave, rename <name>, forget, delete [name])",
		Key:     "b",
		KeyHelp: "the board list",
		KeyHint: "boards",
		Run: func(a *App, rest string) tea.Cmd {
			verb, arg, _ := strings.Cut(strings.TrimSpace(rest), " ")
			if verb == "" {
				id := ""
				if b, err := boardTarget(a, ""); err == nil {
					id = b.ID
				}
				return a.OpenOverlay(newBoardsOverlay(a.Config(), id, ""))
			}
			name := arg
			if verb == "rename" {
				if strings.TrimSpace(arg) == "" {
					a.Sessions().Warn(":board rename <new name>   (acts on the board under the cursor)")
					return nil
				}
				name = ""
			}
			b, err := boardTarget(a, name)
			if err != nil {
				a.Sessions().Warn(err.Error())
				return nil
			}
			switch verb {
			case "suspend":
				return a.OpenOverlay(newBoardsOverlay(a.Config(), b.ID, "suspend"))
			case "resume":
				return resumeBoardCmd(a.Config(), b.ID)
			case "save":
				return setKindCmd(a.Config(), b.ID, boards.Saved)
			case "unsave", "auto":
				return setKindCmd(a.Config(), b.ID, boards.Auto)
			case "rename":
				return renameBoardCmd(b.ID, arg)
			case "forget", "rm":
				return a.OpenOverlay(newBoardsOverlay(a.Config(), b.ID, "forget"))
			case "delete":
				return a.OpenOverlay(newBoardsOverlay(a.Config(), b.ID, "delete"))
			}
			a.Sessions().Warn("unknown :board verb " + verb + "; use suspend, resume, save, unsave, rename, forget or delete")
			return nil
		},
	})
}
