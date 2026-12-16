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
	"github.com/matiri132/claudio/internal/wm"
)

// Boards: each project's open sessions and the layout of their windows,
// saved on their own every few minutes while claudio runs
// (internal/boards). The activity panel shows them as cards; b opens the
// board list, where a board is suspended (its windows close and its
// sessions end) and resumed later on new, empty workspaces with the same
// layout.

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
	// outside counts, per project, the windows on screen at the last
	// save that its suspended or closed board does not hold.
	outside map[string]int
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
	outside  map[string]int
}

func (st *boardsState) view() boardsView {
	st.mu.Lock()
	defer st.mu.Unlock()
	v := boardsView{list: boards.Sorted(st.list), outside: st.outside, sessions: map[string]domain.SessionSummary{}}
	for _, g := range st.groups {
		for _, s := range g.Sessions {
			v.sessions[s.ID] = s
		}
	}
	return v
}

// setList stores the boards; seen, when not nil, is what the last save
// found on screen.
func (st *boardsState) setList(list []boards.Board, seen []boards.Seen) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.list, st.loaded = list, true
	if seen == nil {
		return
	}
	onScreen := map[string]int{}
	for _, s := range seen {
		onScreen[s.Project] = len(s.Members)
	}
	st.outside = map[string]int{}
	for _, b := range list {
		if b.Frozen() && onScreen[b.Project] > 0 {
			st.outside[b.Project] = onScreen[b.Project]
		}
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
		return st.autosaveCmd(groups)
	case load:
		return func() tea.Msg {
			list, err := boards.Load()
			if err != nil {
				return ResultMsg{Warn: "boards: " + err.Error()}
			}
			st.setList(list, nil)
			return PanelsChangedMsg{}
		}
	}
	return nil
}

func (st *boardsState) autosaveCmd(groups []domain.Group) tea.Cmd {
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
			st.setList(list, nil)
			return PanelsChangedMsg{}
		}
		now := boardsNow()
		list, err := boards.Update(func(b []boards.Board) []boards.Board { return boards.Reconcile(b, seen, now) })
		if err != nil {
			return ResultMsg{Warn: "boards not saved: " + err.Error()}
		}
		st.setList(list, seen)
		return PanelsChangedMsg{}
	}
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

// suspendBoardCmd saves what is on screen for the project, marks its board
// suspended so no automatic save touches it, closes its windows and waits
// for its sessions to end.
func suspendBoardCmd(cfg config.Config, project string) tea.Cmd {
	groups := boardsSt.currentGroups()
	return func() tea.Msg {
		// make try levels 1 and 2 promise that real data is only read, but
		// the window manager and the processes are the real ones.
		if lvl := os.Getenv("CLAUDIO_TRY_LEVEL"); lvl == "1" || lvl == "2" {
			return ResultMsg{Warn: "suspend is off at try level " + lvl + ": it would close real windows and end real sessions (use level 3)"}
		}
		m := wm.Detect(focusEnv())
		seen, err := boards.Observe(m, sessionLookup(groups))
		if err != nil {
			return ResultMsg{Err: "cannot suspend: " + err.Error()}
		}
		now := boardsNow()
		var board boards.Board
		var refuse string
		list, err := boards.Update(func(list []boards.Board) []boards.Board {
			if b, ok := boards.Find(list, project); ok && b.Frozen() {
				refuse = b.Name + " is " + string(b.State) + " already"
				return list
			}
			for _, s := range seen {
				if s.Project == project {
					list = boards.SaveNow(list, s, now)
				}
			}
			b, ok := boards.Find(list, project)
			if !ok || b.State != boards.Open {
				refuse = "no session of " + pathutil.FriendlyName(project) + " has a claudio window open"
				return list
			}
			board = b
			return boards.SetState(list, project, boards.Suspended, now)
		})
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list, nil)
		if refuse != "" {
			return ResultMsg{Warn: refuse}
		}
		r, _ := boards.Suspend(boardsDeps(cfg, m, board.Name), board)
		msg := fmt.Sprintf("suspended %s: %d of %d windows closed", board.Name, r.Closed, len(board.Members))
		if len(r.Running) > 0 {
			return ResultMsg{Warn: msg + fmt.Sprintf("; %d sessions still running (%s)", len(r.Running), shortIDs(r.Running)), Reload: true}
		}
		return ResultMsg{Info: msg + ", sessions ended", Reload: true}
	}
}

// resumeBoardCmd opens the board's sessions that are not running on new,
// empty workspaces with the saved layout.
func resumeBoardCmd(cfg config.Config, project string) tea.Cmd {
	return func() tea.Msg {
		list, err := boards.Load()
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		b, ok := boards.Find(list, project)
		if !ok {
			return ResultMsg{Warn: "no board for " + pathutil.FriendlyName(project)}
		}
		m := wm.Detect(focusEnv())
		r, err := boards.Resume(boardsDeps(cfg, m, b.Name), b)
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
			return boards.SetState(l, project, boards.Open, now)
		}); err == nil {
			boardsSt.setList(list, nil)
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

// saveBoardCmd replaces the project's board with what is on screen now,
// suspended or closed boards included.
func saveBoardCmd(project string) tea.Cmd {
	groups := boardsSt.currentGroups()
	return func() tea.Msg {
		seen, err := boards.Observe(wm.Detect(focusEnv()), sessionLookup(groups))
		if err != nil {
			return ResultMsg{Err: "cannot save: " + err.Error()}
		}
		for _, s := range seen {
			if s.Project != project {
				continue
			}
			now := boardsNow()
			list, err := boards.Update(func(l []boards.Board) []boards.Board { return boards.SaveNow(l, s, now) })
			if err != nil {
				return ResultMsg{Err: "boards: " + err.Error()}
			}
			boardsSt.setList(list, seen)
			return ResultMsg{Info: fmt.Sprintf("saved %s: %d sessions on %s", s.Name, len(s.Members), wsList(boards.Board{Members: s.Members}))}
		}
		return ResultMsg{Warn: "nothing to save: no session of " + pathutil.FriendlyName(project) + " has a claudio window open"}
	}
}

func deleteBoardCmd(project string) tea.Cmd {
	return func() tea.Msg {
		list, err := boards.Update(func(l []boards.Board) []boards.Board { return boards.Delete(l, project) })
		if err != nil {
			return ResultMsg{Err: "boards: " + err.Error()}
		}
		boardsSt.setList(list, nil)
		return ResultMsg{Info: "board of " + pathutil.FriendlyName(project) + " forgotten; its sessions are untouched"}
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
	boardTitleStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("75")).Bold(true)
	boardOpenStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("46"))
	boardPausedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	boardFaint       = lipgloss.NewStyle().Faint(true)
	boardCursorStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57")).Bold(true)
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

// boardRow is one board on one line: state, name, where its windows are,
// how many sessions, and since when.
func boardRow(b boards.Board, outside, width int) string {
	when := boardsNow().Sub(b.Since)
	age := string(b.State) + " " + humanAge(when) + " ago"
	if b.State == boards.Open {
		age = "saved " + humanAge(boardsNow().Sub(b.SavedAt)) + " ago"
	}
	count := plural(len(b.Members), "session", "sessions")
	if outside > 0 {
		count += fmt.Sprintf(" (+%d open)", outside)
	}
	const nameW, stateW, wsW, countW = 18, 10, 14, 20
	fixed := 2 + stateW + wsW + countW
	name := ansi.Truncate(b.Name, maxInt(4, minInt(nameW, width-fixed-len(age)-1)), "…")
	left := fmt.Sprintf("%s %s %s %s %s",
		boardGlyph(b.State),
		padRightVisual(name, nameW),
		padRightVisual(string(b.State), stateW),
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
// screen, one card under each board's project. Enter on a card opens the
// board list on that board. It reads the boards kept in memory.
func activityBoards() ([]activity.Board, error) {
	v := boardsSt.view()
	out := make([]activity.Board, 0, len(v.list))
	for _, b := range v.list {
		note := plural(len(b.Members), "session", "sessions")
		if n := v.outside[b.Project]; n > 0 {
			note += fmt.Sprintf(" (+%d open)", n)
		}
		if ws := wsList(b); ws != "" {
			note = ws + " · " + note
		}
		out = append(out, activity.Board{
			Name:       b.Name,
			Projects:   []string{b.Project},
			Sessions:   len(b.Members),
			SessionIDs: memberIDs(b),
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
	project string // board under the cursor, kept across refreshes
	confirm string // "suspend" or "delete" while asking
}

func newBoardsOverlay(cfg config.Config, project, confirm string) *boardsOverlay {
	return &boardsOverlay{cfg: cfg, project: project, confirm: confirm}
}

func (o *boardsOverlay) Title() string { return ":board" }
func (o *boardsOverlay) Init() tea.Cmd { return nil }

// current places the cursor on o.project when it is still listed. A
// question about a board that is gone is dropped, so "y" never lands on
// the board that took its place.
func (o *boardsOverlay) current(list []boards.Board) (boards.Board, bool) {
	found := false
	for i, b := range list {
		if b.Project == o.project {
			o.cursor, found = i, true
		}
	}
	if !found && o.project != "" {
		o.confirm = ""
	}
	if len(list) == 0 {
		return boards.Board{}, false
	}
	o.cursor = maxInt(0, minInt(o.cursor, len(list)-1))
	o.project = list[o.cursor].Project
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
			if what == "suspend" {
				return o, suspendBoardCmd(o.cfg, b.Project)
			}
			return o, deleteBoardCmd(b.Project)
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
			o.project = v.list[o.cursor].Project
		}
	case "k", "up":
		if o.cursor > 0 {
			o.cursor--
			o.project = v.list[o.cursor].Project
		}
	case "enter", "l", "R":
		if has {
			return o, resumeBoardCmd(o.cfg, b.Project)
		}
	case "S":
		if has {
			o.confirm = "suspend"
		}
	case "w":
		if has {
			return o, saveBoardCmd(b.Project)
		}
	case "x":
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
			return "\n  No boards. The automatic save is off ([boards] autosave in the config).\n  Open sessions of a project and press w here, or :board save, to save one."
		}
		return fmt.Sprintf("\n  No boards yet. Every %s claudio saves the sessions each project has open\n  in claudio windows, with the layout of their workspaces.", every)
	}
	inner := maxInt(40, width-4)
	lines := []string{""}
	for i, x := range v.list {
		row := boardRow(x, v.outside[x.Project], inner)
		if i == o.cursor {
			row = boardCursorStyle.Render("▸") + " " + row
		} else {
			row = "  " + row
		}
		lines = append(lines, row)
	}
	lines = append(lines, "", "  "+boardTitleStyle.Render(b.Name)+boardFaint.Render("  "+pathutil.Display(b.Project)))
	working := 0
	for _, m := range b.Members {
		s, known := v.sessions[m.ID]
		glyph := idleDot
		switch {
		case known && (s.Status == domain.StatusWorking || s.Status == domain.StatusWaiting):
			glyph = statusGlyph(s.Status)
			working++
		case known && s.Live:
			glyph = liveDot
		}
		title := m.Title
		if known {
			title = displayTitle(s)
		}
		ws := m.Workspace
		if ws == "" {
			ws = "—"
		}
		lines = append(lines, fmt.Sprintf("    %s %s  %s", glyph, padRightVisual(ansi.Truncate(ws, 12, "…"), 12), ansi.Truncate(title, maxInt(10, inner-20), "…")))
	}
	if n := v.outside[b.Project]; n > 0 {
		lines = append(lines, "", boardFaint.Render(fmt.Sprintf("  %s of this project open outside the board: resume it to add them, or press w to save what is open as the board.", plural(n, "window", "windows"))))
	}
	switch o.confirm {
	case "suspend":
		warn := fmt.Sprintf("Suspend %s? Closes %s and ends their sessions; the conversations are kept.", b.Name, plural(len(b.Members), "window", "windows"))
		if working > 0 {
			warn += fmt.Sprintf(" %s working or waiting and will lose the turn in progress.", plural(working, "session is", "sessions are"))
		}
		lines = append(lines, "", "  "+cardWarn.Render(warn+" [y/n]"))
	case "delete":
		lines = append(lines, "", "  "+cardWarn.Render(fmt.Sprintf("Forget the board of %s? Its sessions and windows are not touched. [y/n]", b.Name)))
	}
	return strings.Join(lines, "\n")
}

func (o *boardsOverlay) HelpLine() string {
	if o.confirm != "" {
		return "[y] yes • [n] no"
	}
	return "[↵] resume / focus • [S] suspend • [w] save now • [x] forget • [esc] back"
}

// boardTarget is the project a :board command acts on: the board named in
// rest, else the project under the cursor.
func boardTarget(a *App, name string) (string, error) {
	if name = strings.TrimSpace(name); name != "" {
		if b, ok := boards.FindByName(boardsSt.view().list, name); ok {
			return b.Project, nil
		}
		return "", fmt.Errorf("no board named %q", name)
	}
	if g := a.Sessions().CursorGroup(); g != nil {
		return g.Path, nil
	}
	if s := a.Sessions().CursorSession(); s != nil {
		for _, g := range boardsSt.currentGroups() {
			for _, gs := range g.Sessions {
				if gs.ID == s.ID {
					return g.Path, nil
				}
			}
		}
	}
	return "", fmt.Errorf("put the cursor on a project or name the board: :board <verb> <name>")
}

func init() {
	RegisterLoadedObserver(boardsSt.observe)
	RegisterBoards(activityBoards, func(a *App, b activity.Board) tea.Cmd {
		project := ""
		if len(b.Projects) > 0 {
			project = b.Projects[0]
		}
		return a.OpenOverlay(newBoardsOverlay(a.Config(), project, ""))
	})
	RegisterCommand(Command{
		Names:   []string{"board", "boards"},
		Usage:   ":board [verb]",
		Help:    "each project's open sessions and window layout, saved every few minutes (suspend, resume, save, forget [name])",
		Key:     "b",
		KeyHelp: "boards",
		Run: func(a *App, rest string) tea.Cmd {
			verb, name, _ := strings.Cut(strings.TrimSpace(rest), " ")
			if verb == "" {
				project := ""
				if g := a.Sessions().CursorGroup(); g != nil {
					project = g.Path
				}
				return a.OpenOverlay(newBoardsOverlay(a.Config(), project, ""))
			}
			project, err := boardTarget(a, name)
			if err != nil {
				a.Sessions().Warn(err.Error())
				return nil
			}
			_, exists := boards.Find(boardsSt.view().list, project)
			switch verb {
			case "suspend", "forget", "delete", "rm":
				if !exists {
					a.Sessions().Warn("no board for " + pathutil.FriendlyName(project) + " yet; :board save makes one from its open windows")
					return nil
				}
			}
			switch verb {
			case "suspend":
				return a.OpenOverlay(newBoardsOverlay(a.Config(), project, "suspend"))
			case "resume":
				return resumeBoardCmd(a.Config(), project)
			case "save":
				return saveBoardCmd(project)
			case "forget", "delete", "rm":
				return a.OpenOverlay(newBoardsOverlay(a.Config(), project, "delete"))
			}
			a.Sessions().Warn("unknown :board verb " + verb + "; use suspend, resume, save or forget")
			return nil
		},
	})
}
