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

// fakeI3 answers i3-msg like a desktop whose session windows are listed
// in windows (role → workspace). Closing a window removes it; resuming a
// session adds it back on the workspace the last layout went to.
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
			nodes = append(nodes, map[string]any{
				"type": "con", "layout": "splith", "percent": 1 / float64(len(roles)), "window": id,
				"window_properties": map[string]string{"window_role": r},
			})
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
			out[strings.TrimPrefix(role, wm.RolePrefix)] = 1000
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
	st.list, st.loaded, st.busy, st.lastSave, st.groups, st.outside = nil, false, false, time.Time{}, nil, nil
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

func TestBoardsAutosavePanelAndClose(t *testing.T) {
	app, f, now := boardsTest(t, map[string]string{role(acme1111): "3", role(acme2222): "3", role(init3333): "5: web"})
	refresh(app)

	list := loadBoards(t)
	if len(list) != 2 || list[0].Name != "acme-api" || len(list[0].Members) != 2 || list[0].State != boards.Open || list[1].Workspaces()[0] != "5: web" {
		t.Fatalf("boards after the first save = %+v", list)
	}
	if len(list[0].Layouts) != 1 || len(list[0].Layouts[0].Windows()) != 2 {
		t.Errorf("layout of acme-api = %+v", list[0].Layouts)
	}
	snapshot(t, app, "boards_panel")

	// A refresh before the interval does not read the screen again.
	n := len(f.calls)
	refresh(app)
	if len(f.calls) != n {
		t.Errorf("saved again before the interval: %q", f.calls[n:])
	}

	// Every window closed by hand; the next save closes both boards and
	// keeps what they held.
	f.windows = map[string]string{}
	*now = now.Add(3 * time.Minute)
	refresh(app)
	list = loadBoards(t)
	if list[0].State != boards.Closed || len(list[0].Members) != 2 || list[1].State != boards.Closed {
		t.Fatalf("boards after closing every window = %+v", list)
	}
	if view := app.View(); !strings.Contains(view, "board acme-api") || strings.Count(view, "closed") < 2 {
		t.Errorf("activity panel does not show the closed boards:\n%s", view)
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
	if v := app.View(); !strings.Contains(v, "Suspend acme-api? Closes 2 windows") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	pressRun(app, "y")
	if len(f.windows) != 0 {
		t.Errorf("windows left after suspend: %v", f.windows)
	}
	list := loadBoards(t)
	if list[0].State != boards.Suspended || len(list[0].Members) != 2 {
		t.Fatalf("board after suspend = %+v", list[0])
	}
	if !strings.Contains(app.View(), "suspended acme-api: 2 of 2 windows closed") {
		t.Errorf("no report of the suspend:\n%s", app.View())
	}

	// Opening one session of the suspended board by hand does not touch it.
	f.windows[role(acme1111)] = "8"
	*now = now.Add(3 * time.Minute)
	refresh(app)
	if got := loadBoards(t)[0]; got.State != boards.Suspended || len(got.Members) != 2 {
		t.Fatalf("suspended board changed by a save: %+v", got)
	}
	if !strings.Contains(app.View(), "1 window of this project open outside the board") {
		t.Errorf("window outside the board not shown:\n%s", app.View())
	}

	// Resume opens only the session that is not running, on a new
	// workspace with the saved layout.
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
	app, f, _ := boardsTest(t, map[string]string{role(acme1111): "3"})
	refresh(app)
	t.Setenv("CLAUDIO_TRY_LEVEL", "2")
	run(app, suspendBoardCmd(app.Config(), loadBoards(t)[0].Project))
	if len(f.windows) != 1 || !strings.Contains(app.View(), "suspend is off at try level 2") {
		t.Errorf("suspend ran at try level 2: windows %v\n%s", f.windows, app.View())
	}
}

func TestBoardCommandsNeedABoard(t *testing.T) {
	app, _, _ := boardsTest(t, map[string]string{})
	refresh(app)
	typeCommand(app, "board suspend")
	if v := app.View(); !strings.Contains(v, "no board for") || app.Overlay() != nil {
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
	app, _, _ := boardsTest(t, map[string]string{role(init3333): "5"})
	refresh(app)
	typeCommand(app, "board forget initech-web")
	if v := app.View(); !strings.Contains(v, "Forget the board of initech-web?") {
		t.Fatalf("no confirmation:\n%s", v)
	}
	pressRun(app, "y")
	if list := loadBoards(t); len(list) != 0 {
		t.Errorf("board left after forget: %+v", list)
	}
}
