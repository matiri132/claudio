package tui

import (
	"encoding/json"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/boards"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/wm"
)

const (
	acme1111 = "11111111-1111-4111-8111-111111111111"
	acme2222 = "22222222-2222-4222-8222-222222222222"
	init3333 = "33333333-3333-4333-8333-333333333333"
)

// fakeI3 answers i3-msg like a desktop whose windows are listed in windows
// (key → workspace): a claudio role is a session window, "claudio" is
// claudio's own window, and any other key another program's window titled
// with it. Closing a window removes it; resuming a session adds it back on
// the workspace the last layout went to.
type fakeI3 struct {
	mu      sync.Mutex
	windows map[string]string
	calls   []string
	spawned []launch.Options
	lastWS  string
}

func (f *fakeI3) tree() string {
	byWS := map[string][]string{}
	for role, ws := range f.windows {
		byWS[ws] = append(byWS[ws], role)
	}
	var names []string
	for ws := range byWS {
		names = append(names, ws)
	}
	sort.Strings(names)
	var workspaces []map[string]any
	id := int64(100)
	for _, ws := range names {
		roles := byWS[ws]
		sort.Strings(roles)
		var nodes []map[string]any
		for _, r := range roles {
			id++
			node := map[string]any{"type": "con", "layout": "splith", "percent": 1 / float64(len(roles)), "window": id, "name": r}
			if strings.HasPrefix(r, wm.RolePrefix) {
				node["window_properties"] = map[string]string{"window_role": r}
			}
			nodes = append(nodes, node)
		}
		workspaces = append(workspaces, map[string]any{"type": "workspace", "name": ws, "layout": "splith", "nodes": nodes})
	}
	root := map[string]any{"type": "root", "nodes": []any{map[string]any{"type": "output", "nodes": []any{
		map[string]any{"type": "con", "name": "content", "nodes": workspaces},
	}}}}
	b, _ := json.Marshal(root)
	return string(b)
}

func (f *fakeI3) env() wm.Env {
	return wm.Env{
		Getenv: func(k string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "i3"}[k] },
		LookPath: func(tool string) (string, error) {
			if tool == "i3-msg" {
				return "/usr/bin/i3-msg", nil
			}
			return "", exec.ErrNotFound
		},
		Run: func(_ string, args ...string) (string, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			line := strings.Join(args, " ")
			f.calls = append(f.calls, line)
			switch {
			case line == "-t get_tree":
				return f.tree(), nil
			case line == "-t get_workspaces":
				var list []map[string]any
				seen := map[string]bool{}
				for _, ws := range f.windows {
					if !seen[ws] {
						seen[ws] = true
						list = append(list, map[string]any{"num": numOf(ws), "name": ws})
					}
				}
				b, _ := json.Marshal(list)
				return string(b), nil
			case strings.HasPrefix(line, "workspace "):
				f.lastWS = strings.Trim(strings.TrimPrefix(line, "workspace "), `"`)
			case strings.HasSuffix(line, "] kill"):
				for role := range f.windows {
					if strings.Contains(line, `"^`+role+`$"`) {
						delete(f.windows, role)
						return `[{"success":true}]`, nil
					}
				}
				return `[{"success":false}]`, nil
			}
			return `[{"success":true}]`, nil
		},
	}
}

func numOf(ws string) int {
	n := 0
	for _, r := range ws {
		if r < '0' || r > '9' {
			break
		}
		n = n*10 + int(r-'0')
	}
	if n == 0 {
		return -1
	}
	return n
}

// boardsTest turns the boards feature on against a fake i3 and a fake
// clock, and returns the app with the sessions loaded once.
func boardsTest(t *testing.T, windows map[string]string) (*App, *fakeI3, *time.Time) {
	t.Helper()
	f := &fakeI3{windows: windows}
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	savedEnv, savedObs, savedNow := focusEnv, boardsObserving, boardsNow
	savedSpawn, savedLive, savedSignal, savedSleep := boardsSpawn, boardsLive, boardsSignal, boardsSleep
	t.Cleanup(func() {
		focusEnv, boardsObserving, boardsNow = savedEnv, savedObs, savedNow
		boardsSpawn, boardsLive, boardsSignal, boardsSleep = savedSpawn, savedLive, savedSignal, savedSleep
		boardsSt.reset()
	})
	boardsSt.reset()
	focusEnv = f.env
	boardsObserving = true
	boardsNow = func() time.Time { return now }
	boardsSleep = func(time.Duration) {}
	boardsSignal = func(int, syscall.Signal) error { return nil }
	boardsLive = func() (map[string]int, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := map[string]int{}
		for role := range f.windows {
			if id, ok := strings.CutPrefix(role, wm.RolePrefix); ok {
				out[id] = 1000
			}
		}
		return out, nil
	}
	boardsSpawn = func(_ config.Config, o launch.Options) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.spawned = append(f.spawned, o)
		f.windows[wm.ForSession(o.SessionID).Role] = f.lastWS
		return nil
	}
	app := newTestApp(t)
	// Building the app ran the observer once and dropped its command.
	boardsSt.reset()
	return app, f, &now
}

func (st *boardsState) reset() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.list, st.loaded, st.busy, st.lastSave, st.groups = nil, false, false, time.Time{}, nil
}

// run executes a command and feeds what it returns back to the app,
// following batches, the way the Bubble Tea runtime does.
func run(app *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch m := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range m {
			run(app, c)
		}
	default:
		_, next := app.Update(m)
		run(app, next)
	}
}

// refresh reloads the sessions and runs whatever the refresh starts.
func refresh(app *App) {
	run(app, func() tea.Msg { return loadSessionsCmd(nil)() })
}

func pressRun(app *App, key string) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	if key == "enter" {
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	_, cmd := app.Update(msg)
	run(app, cmd)
}

func role(id string) string { return wm.ForSession(id).Role }

func loadBoards(t *testing.T) []boards.Board {
	t.Helper()
	list, err := boards.Load()
	if err != nil {
		t.Fatal(err)
	}
	return boards.Sorted(list)
}

// typeCommandRun types a command line and runs what it returns.
func typeCommandRun(app *App, line string) {
	press(app, ":")
	for _, r := range line {
		if r == ' ' {
			press(app, "space")
			continue
		}
		press(app, string(r))
	}
	pressRun(app, "enter")
}

// focusBoard puts the activity panel's cursor on the card of the board
// named name.
func focusBoard(t *testing.T, app *App, name string) {
	t.Helper()
	focusCard(t, app, func(e activity.Entry) bool { return e.Board != nil && e.Board.Name == name })
}

// A workspace with two sessions and nothing else is an auto board, shown
// beside each project it touches; with every window closed it stays as
// closed, and it is dropped once closed for longer than closed_idle.
func TestBoardsAutosavePanelAndClose(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{
		role(acme1111): "3", role(init3333): "3",
		role(acme2222): "5: web", "chromium": "5: web",
	})
	refresh(app)

	list := loadBoards(t)
	if len(list) != 1 || list[0].Name != "acme-api · ws 3" || list[0].Kind != boards.Auto || len(list[0].Members) != 2 || list[0].State != boards.Open {
		t.Fatalf("boards after the first save = %+v", list)
	}
	if len(list[0].Layouts) != 1 || len(list[0].Layouts[0].Windows()) != 2 {
		t.Errorf("layout = %+v", list[0].Layouts)
	}
	if view := app.View(); strings.Count(view, "board acme-api · ws 3") != 2 || !strings.Contains(view, "1 board") {
		t.Errorf("the board is not beside both projects, counted once:\n%s", view)
	}
	snapshot(t, app, "boards_panel")

	// A refresh before the interval does not read the screen again.
	n := len(f.calls)
	refresh(app)
	if len(f.calls) != n {
		t.Errorf("saved again before the interval: %q", f.calls[n:])
	}

	// Every window closed by hand: the board is closed and keeps what it
	// held, still listed.
	f.windows = map[string]string{}
	*now = now.Add(3 * time.Minute)
	refresh(app)
	list = loadBoards(t)
	if len(list) != 1 || list[0].State != boards.Closed || len(list[0].Members) != 2 {
		t.Fatalf("boards after closing every window = %+v", list)
	}
	if view := app.View(); !strings.Contains(view, "board acme-api · ws 3") || !strings.Contains(view, "closed") {
		t.Errorf("activity panel does not show the closed board:\n%s", view)
	}

	// Four days later (closed_idle is 3d) the auto board is gone.
	*now = now.Add(4 * 24 * time.Hour)
	refresh(app)
	if list = loadBoards(t); len(list) != 0 {
		t.Fatalf("auto board kept past closed_idle: %+v", list)
	}
}

// Two sessions beside a browser are not a board; beside claudio's own
// window they are. Once a board, other windows joining it are ignored.
func TestBoardsNeedAWorkspaceOfTheirOwn(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{
		role(acme1111): "3", role(acme2222): "3", "chromium": "3",
	})
	refresh(app)
	if list := loadBoards(t); len(list) != 0 {
		t.Fatalf("a workspace shared with a browser became a board: %+v", list)
	}
	delete(f.windows, "chromium")
	f.windows["claudio"] = "3"
	*now = now.Add(3 * time.Minute)
	refresh(app)
	list := loadBoards(t)
	if len(list) != 1 || len(list[0].Members) != 2 {
		t.Fatalf("claudio's window kept the sessions from being a board: %+v", list)
	}
	f.windows["chromium"] = "3"
	f.windows[role(init3333)] = "3"
	*now = now.Add(3 * time.Minute)
	refresh(app)
	if list = loadBoards(t); len(list) != 1 || list[0].State != boards.Open || len(list[0].Members) != 3 {
		t.Fatalf("a browser joining the board changed it: %+v", list)
	}
}

// [boards] min_sessions = 1 takes a session alone on its workspace as a
// board; auto_expire = "0" keeps auto boards however long they are closed.
func TestBoardsConfigurable(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "5", "chromium": "5"})
	app.sessions.cfg.Boards.MinSessions = 1
	app.sessions.cfg.Boards.AutoExpire = "0"
	refresh(app)
	list := loadBoards(t)
	if len(list) != 1 || list[0].Name != "acme-api · ws 3" || len(list[0].Members) != 1 {
		t.Fatalf("boards with min_sessions = 1: %+v", list)
	}
	f.windows = map[string]string{}
	*now = now.Add(3 * time.Minute)
	refresh(app)
	*now = now.Add(30 * 24 * time.Hour)
	refresh(app)
	if list = loadBoards(t); len(list) != 1 || list[0].State != boards.Closed || list[0].IsSaved() {
		t.Fatalf("auto board with auto_expire = 0 after 30 days closed: %+v", list)
	}
	press(app, "b")
	if v := app.View(); !strings.Contains(v, "never forgotten") {
		t.Errorf("the board list does not say the auto board stays:\n%s", v)
	}
}

// w on a board card saves it: it stays listed with every window closed,
// past closed_idle; w again lets it go.
func TestBoardsSave(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3"})
	refresh(app)
	focusBoard(t, app, "acme-api · ws 3")
	pressRun(app, "w")
	if list := loadBoards(t); len(list) != 1 || !list[0].IsSaved() {
		t.Fatalf("w did not save the board: %+v", list)
	}
	if view := app.View(); !strings.Contains(view, "saved acme-api · ws 3: it stays in the activity panel") || !strings.Contains(view, "◆ saved") {
		t.Errorf("no confirmation or mark:\n%s", view)
	}
	f.windows = map[string]string{}
	*now = now.Add(10 * 24 * time.Hour)
	refresh(app)
	list := loadBoards(t)
	if len(list) != 1 || list[0].State != boards.Closed {
		t.Fatalf("saved board after ten days closed: %+v", list)
	}
	if view := app.View(); !strings.Contains(view, "board acme-api · ws 3") {
		t.Errorf("the saved board left the panel:\n%s", view)
	}
	focusBoard(t, app, "acme-api · ws 3")
	pressRun(app, "w")
	if list := loadBoards(t); list[0].IsSaved() || !strings.Contains(app.View(), "is an auto board again") {
		t.Fatalf("w again did not unsave: %+v\n%s", list, app.View())
	}
}

// :board rename names the board under the cursor and saves it, so the
// automatic name does not come back.
func TestBoardsRename(t *testing.T) {
	app, _, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3"})
	refresh(app)
	focusBoard(t, app, "acme-api · ws 3")
	typeCommandRun(app, "board rename sprint 42")
	list := loadBoards(t)
	if len(list) != 1 || list[0].Name != "sprint 42" || !list[0].IsSaved() {
		t.Fatalf("rename = %+v", list)
	}
	*now = now.Add(3 * time.Minute)
	refresh(app)
	if list = loadBoards(t); list[0].Name != "sprint 42" {
		t.Fatalf("the automatic name came back: %+v", list)
	}
}

func TestBoardsSuspendAndResume(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3"})
	refresh(app)

	press(app, "b")
	if app.Overlay() == nil {
		t.Fatal("b did not open the board list")
	}
	snapshot(t, app, "boards_overlay")

	press(app, "S")
	if v := app.View(); !strings.Contains(v, "Suspend acme-api · ws 3? Closes 2 windows") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	pressRun(app, "y")
	if len(f.windows) != 0 {
		t.Errorf("windows left after suspend: %v", f.windows)
	}
	list := loadBoards(t)
	if list[0].State != boards.Suspended || len(list[0].Members) != 2 || !list[0].IsSaved() {
		t.Fatalf("board after suspend = %+v, want it suspended and saved", list[0])
	}
	if !strings.Contains(app.View(), "suspended acme-api · ws 3: 2 of 2 windows closed, sessions ended; saved") {
		t.Errorf("no report of the suspend:\n%s", app.View())
	}

	// Opening one session of the suspended board by hand does not touch it.
	f.windows[role(acme1111)] = "8"
	*now = now.Add(3 * time.Minute)
	refresh(app)
	if got := loadBoards(t); len(got) != 1 || got[0].State != boards.Suspended || len(got[0].Members) != 2 {
		t.Fatalf("suspended board changed by a save: %+v", got)
	}

	// Resume opens only the session that is not running, on a new
	// workspace named after the board's project, with the saved layout.
	f.calls = nil
	pressRun(app, "enter")
	if len(f.spawned) != 1 || f.spawned[0].SessionID != acme2222 || f.spawned[0].Cwd == "" {
		t.Fatalf("spawned = %+v", f.spawned)
	}
	if !strings.Contains(f.spawned[0].WindowTitle, "acme-api") {
		t.Errorf("window title = %q", f.spawned[0].WindowTitle)
	}
	var sawWorkspace, sawLayout bool
	for _, c := range f.calls {
		sawWorkspace = sawWorkspace || c == `workspace "1: acme-api"`
		sawLayout = sawLayout || strings.HasPrefix(c, "append_layout ")
	}
	if !sawWorkspace || !sawLayout {
		t.Errorf("layout not restored on a new workspace: %q", f.calls)
	}
	if got := loadBoards(t)[0]; got.State != boards.Open {
		t.Errorf("board after resume = %+v", got)
	}
}

func TestBoardsSkipAFailedLoad(t *testing.T) {
	app, f, _ := boardsTest(t, map[string]string{role(acme1111): "3"})
	if cmd := boardsSt.observe(app.Config(), nil); cmd != nil || len(f.calls) != 0 {
		t.Errorf("autosave ran without sessions: %q", f.calls)
	}
}

func TestBoardsSuspendIsOffAtTryLevels(t *testing.T) {
	app, f, _ := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3"})
	refresh(app)
	t.Setenv("CLAUDIO_TRY_LEVEL", "2")
	run(app, suspendBoardCmd(app.Config(), loadBoards(t)[0].ID))
	if len(f.windows) != 2 || !strings.Contains(app.View(), "suspend is off at try level 2") {
		t.Errorf("suspend ran at try level 2: windows %v\n%s", f.windows, app.View())
	}
}

func TestBoardCommandsNeedABoard(t *testing.T) {
	app, _, _ := boardsTest(t, map[string]string{})
	refresh(app)
	typeCommand(app, "board suspend")
	if v := app.View(); !strings.Contains(v, "no board holds sessions of") || app.Overlay() != nil {
		t.Errorf(":board suspend without a board:\n%s", v)
	}
	typeCommand(app, "board resume nosuch")
	if v := app.View(); !strings.Contains(v, `no board named "nosuch"`) {
		t.Errorf(":board resume with an unknown name:\n%s", v)
	}
	press(app, "b")
	if v := app.View(); !strings.Contains(v, "No boards yet") {
		t.Errorf("empty board list:\n%s", v)
	}
}

func TestBoardsForget(t *testing.T) {
	app, _, _ := boardsTest(t, map[string]string{role(acme1111): "5", role(acme2222): "5"})
	refresh(app)
	typeCommand(app, "board forget acme-api · ws 5")
	if v := app.View(); !strings.Contains(v, "Forget the board acme-api · ws 5?") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	pressRun(app, "y")
	if list := loadBoards(t); len(list) != 0 {
		t.Errorf("board left after forget: %+v", list)
	}
}

// D on a board card asks, then closes the windows of its sessions, waits
// for them to end and deletes the board; the next save does not take the
// sessions back as a board. n leaves everything as it was.
func TestBoardsCloseAndDelete(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3", "chromium": "4"})
	refresh(app)
	focusBoard(t, app, "acme-api · ws 3")
	pressRun(app, "D")
	if v := app.View(); !strings.Contains(v, "Delete the board acme-api · ws 3? Closes 2 windows of its sessions and ends them") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	press(app, "n")
	if len(f.windows) != 3 || len(loadBoards(t)) != 1 {
		t.Fatalf("n changed something: windows %v, boards %+v", f.windows, loadBoards(t))
	}

	press(app, "D")
	pressRun(app, "y")
	if len(f.windows) != 1 || f.windows["chromium"] != "4" {
		t.Errorf("windows after delete = %v, want only chromium", f.windows)
	}
	if list := loadBoards(t); len(list) != 0 {
		t.Fatalf("board left after delete: %+v", list)
	}
	if v := app.View(); !strings.Contains(v, "deleted board acme-api · ws 3: 2 windows closed, sessions ended") {
		t.Errorf("no report of the delete:\n%s", v)
	}
	*now = now.Add(3 * time.Minute)
	refresh(app)
	if list := loadBoards(t); len(list) != 0 {
		t.Errorf("the next save made a board again: %+v", list)
	}
}

// A board with no session open is deleted without closing anything; D on
// a session card only says where to press it; try levels 1 and 2 refuse.
func TestBoardsCloseAndDeleteEdges(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3"})
	refresh(app)
	f.windows = map[string]string{}
	*now = now.Add(3 * time.Minute)
	refresh(app)

	focusCard(t, app, func(e activity.Entry) bool { return e.Session != nil })
	pressRun(app, "D")
	if app.Overlay() != nil || !strings.Contains(app.View(), "D closes and deletes a board: move to its card") {
		t.Fatalf("D on a session card:\n%s", app.View())
	}

	t.Setenv("CLAUDIO_TRY_LEVEL", "1")
	run(app, closeAndDeleteBoardCmd(app.Config(), loadBoards(t)[0].ID))
	if len(loadBoards(t)) != 1 || !strings.Contains(app.View(), "delete is off at try level 1") {
		t.Fatalf("delete ran at try level 1:\n%s", app.View())
	}
	t.Setenv("CLAUDIO_TRY_LEVEL", "")

	focusBoard(t, app, "acme-api · ws 3")
	pressRun(app, "D")
	if v := app.View(); !strings.Contains(v, "None of its sessions is open, so no window closes") {
		t.Fatalf("confirmation for a closed board:\n%s", v)
	}
	pressRun(app, "y")
	if list := loadBoards(t); len(list) != 0 || !strings.Contains(app.View(), "none of its sessions was open") {
		t.Fatalf("closed board after delete: %+v\n%s", list, app.View())
	}
}
