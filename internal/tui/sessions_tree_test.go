package tui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/tree"
	"github.com/matiri132/claudio/internal/wm"
)

var activityNow = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

// pct points at a number: a context use, or a cost.
func pct(f float64) *float64 { return &f }

// activitySessions is a small desk: two projects with work in flight, an
// old starred session and an old one that goes to the history.
func activitySessions() []domain.SessionSummary {
	at := func(d time.Duration) time.Time { return activityNow.Add(-d) }
	return []domain.SessionSummary{
		{ID: "a1", Cwd: "/home/u/acme-api", Title: "ACME-118 ACME-121 nightly ETL retries", CustomTitle: "ACME-118 ACME-121 nightly ETL retries",
			Tickets: []string{"ACME-118", "ACME-121"}, Live: true, Status: domain.StatusWorking, StatusSince: at(3 * time.Minute),
			LastActivity: at(time.Minute), ContextPct: pct(62), CostUSD: pct(3.1)},
		{ID: "a2", Cwd: "/home/u/acme-api", Title: "ACME-130 rotate TLS certificates", CustomTitle: "ACME-130 rotate TLS certificates",
			Tickets: []string{"ACME-130"}, Live: true, Status: domain.StatusWaiting, StatusSince: at(40 * time.Second),
			LastActivity: at(2 * time.Minute), ContextPct: pct(18)},
		{ID: "a3", Cwd: "/home/u/acme-api", Title: "explore flaky tests", LastActivity: at(26 * time.Hour)},
		{ID: "a4", Cwd: "/home/u/acme-api", Title: "old spike", LastActivity: at(20 * 24 * time.Hour)},
		{ID: "w1", Cwd: "/home/u/initech-web", Title: "WEB-42 landing page copy", CustomTitle: "WEB-42 landing page copy",
			Tickets: []string{"WEB-42"}, Live: true, Status: domain.StatusDone, StatusSince: at(2 * time.Minute),
			LastActivity: at(2 * time.Minute), ContextPct: pct(91)},
		{ID: "g1", Cwd: "/home/u/globex-infra", Title: "OPS-7 terraform state migration", CustomTitle: "OPS-7 terraform state migration",
			Tickets: []string{"OPS-7"}, LastActivity: at(30 * 24 * time.Hour)},
	}
}

// newActivityApp builds the TUI over activitySessions, with g1 starred, at
// the given terminal size and without colours.
func newActivityApp(t *testing.T, width, height int, boards ...activity.Board) *App {
	t.Helper()
	return newActivityAppWith(t, config.Default(), width, height, boards...)
}

func newActivityAppWith(t *testing.T, cfg config.Config, width, height int, boards ...activity.Board) *App {
	t.Helper()
	home := testkit.Home(t)
	prevNow := timeNow
	timeNow = func() time.Time { return activityNow }
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	// The header's "today" comes from an enricher this helper skips: start
	// from "unknown" whatever an earlier test left there.
	usageMu.Lock()
	prevToday, prevKnown := usageToday, usageTodayKnown
	usageTodayKnown = false
	usageMu.Unlock()
	t.Cleanup(func() {
		timeNow = prevNow
		lipgloss.SetColorProfile(prevProfile)
		usageMu.Lock()
		usageToday, usageTodayKnown = prevToday, prevKnown
		usageMu.Unlock()
	})
	meta, err := metadata.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := meta.ToggleStar("g1"); err != nil {
		t.Fatal(err)
	}
	app := New(cfg, meta)
	send(app, tea.WindowSizeMsg{Width: width, Height: height})
	groups := domain.BuildGroups(activitySessions(), home, nil)
	send(app, sessionsLoadedMsg{groups: groups, boards: boards})
	return app
}

// selectSessionPrefix puts the cursor on the first session whose id
// starts with prefix, unfolding every row on the way, and returns its id.
func selectSessionPrefix(t *testing.T, app *App, prefix string) string {
	t.Helper()
	v := app.Sessions()
	for range 4 {
		for i, r := range v.treeRows {
			if r.Session != nil && strings.HasPrefix(r.Session.ID, prefix) {
				v.treeIdx, v.treeSel = i, r.Key
				return r.Session.ID
			}
		}
		for _, r := range v.treeRows {
			if r.Expandable && !r.Expanded {
				v.setFold(r.Key, true)
			}
		}
	}
	t.Fatalf("no session %s… in the tree: %v", prefix, rowKeys(app))
	return ""
}

// selectRow puts the cursor on the row with the key.
func selectRow(t *testing.T, app *App, key string) {
	t.Helper()
	v := app.Sessions()
	i := tree.Index(v.treeRows, key)
	if i < 0 {
		t.Fatalf("no row %s in %v", key, rowKeys(app))
	}
	v.treeIdx, v.treeSel = i, key
}

func rowKeys(app *App) []string {
	var out []string
	for _, r := range app.Sessions().treeRows {
		out = append(out, r.Key)
	}
	return out
}

func keysText(app *App) string { return strings.Join(rowKeys(app), " ") }

func cursorKey(app *App) string {
	if r := app.Sessions().treeCursor(); r != nil {
		return r.Key
	}
	return ""
}

var suspendedBoard = activity.Board{ID: "b9", Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 3,
	SavedAt: activityNow.Add(-2 * time.Hour), State: "suspended", Since: activityNow.Add(-5 * time.Hour),
	Workspaces: []string{"3"}, Note: "ws 3 · 3 sessions"}

func TestTreeSnapshots(t *testing.T) {
	t.Run("tree_160", func(t *testing.T) {
		snapshot(t, newActivityApp(t, 160, 45, suspendedBoard), "tree_160")
	})
	t.Run("tree_100", func(t *testing.T) {
		snapshot(t, newActivityApp(t, 100, 40, suspendedBoard), "tree_100")
	})
	t.Run("tree_all", func(t *testing.T) {
		app := newActivityApp(t, 120, 40)
		typeCommand(app, "activity")
		press(app, "j", "j", "j")
		snapshot(t, app, "tree_all")
	})
	t.Run("tree_filter", func(t *testing.T) {
		app := newActivityApp(t, 120, 30)
		press(app, "/", "a", "c", "m", "e")
		snapshot(t, app, "tree_filter")
	})
}

// The view never grows past the terminal, whatever the tree holds.
func TestTreeFitsTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 30}, {100, 24}, {80, 20}, {60, 14}} {
		app := newActivityApp(t, size[0], size[1], suspendedBoard)
		lines := strings.Split(app.View(), "\n")
		if len(lines) > size[1] {
			t.Errorf("%dx%d: view has %d lines", size[0], size[1], len(lines))
		}
		for i, l := range lines {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: line %d is %d cells wide", size[0], size[1], i, w)
			}
		}
	}
}

// Now mode: the starred session on top, then the projects with open or
// recent sessions, the most urgent first; the rest waits in the history.
func TestTreeRows(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	want := "sec:pinned pin:g1 p:/home/u/acme-api s:a2 s:a1 s:a3 p:/home/u/initech-web s:w1 sec:history"
	if got := keysText(app); got != want {
		t.Fatalf("rows = %s\nwant   %s", got, want)
	}
	view := ansi.Strip(app.View())
	for _, text := range []string{"PINNED", "History · 2 left out", "needs you", "working", "done", "2/4"} {
		if !strings.Contains(view, text) {
			t.Errorf("tree lacks %q:\n%s", text, view)
		}
	}
}

func TestTreeKeys(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	steps := []struct{ key, want string }{
		{"j", "pin:g1"},
		{"j", "p:/home/u/acme-api"},
		{"l", "s:a2"},               // an unfolded row: l goes to its first child
		{"h", "p:/home/u/acme-api"}, // a row without children: h goes to its parent
		{"G", "sec:history"},
		{"g", "sec:pinned"},
	}
	for _, st := range steps {
		press(app, st.key)
		if got := cursorKey(app); got != st.want {
			t.Fatalf("after %s: cursor on %s, want %s", st.key, got, st.want)
		}
	}
	selectRow(t, app, "p:/home/u/acme-api")
	press(app, "h") // fold
	if strings.Contains(keysText(app), "s:a2") || cursorKey(app) != "p:/home/u/acme-api" {
		t.Fatalf("h did not fold acme-api: %s", keysText(app))
	}
	press(app, "l") // unfold
	if !strings.Contains(keysText(app), "s:a2") {
		t.Fatalf("l did not unfold acme-api: %s", keysText(app))
	}
	press(app, "enter") // Enter folds a row that is not a session or a board
	if strings.Contains(keysText(app), "s:a2") {
		t.Fatalf("enter did not fold acme-api: %s", keysText(app))
	}
	press(app, "G", "enter")
	if !strings.Contains(keysText(app), "h:") {
		t.Fatalf("enter did not unfold the history: %s", keysText(app))
	}
	// A refresh keeps the folds and the cursor.
	send(app, sessionsLoadedMsg{groups: v.groups})
	if cursorKey(app) != "sec:history" || strings.Contains(keysText(app), "s:a2") {
		t.Fatalf("refresh lost the folds or the cursor: %s on %s", keysText(app), cursorKey(app))
	}
}

// Enter on an open session focuses its window and clears its unseen mark;
// a new status brings the mark back, and focusing its window in the
// window manager clears it again.
func TestTreeUnseen(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	header := func() string { return strings.SplitN(app.View(), "\n", 2)[0] }
	if !strings.Contains(header(), doneGlyph+" 1 unseen") {
		t.Fatalf("header lacks the unseen chip: %s", header())
	}
	selectRow(t, app, "s:w1")
	if _, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("enter on an open session returns no command")
	}
	if strings.Contains(header(), "unseen") {
		t.Fatalf("enter did not clear the mark: %s", header())
	}

	sessions := activitySessions()
	for i := range sessions {
		if sessions[i].ID == "w1" {
			sessions[i].StatusSince = activityNow
		}
	}
	groups := domain.BuildGroups(sessions, "/home/u", nil)
	send(app, sessionsLoadedMsg{groups: groups})
	if !strings.Contains(header(), "1 unseen") {
		t.Fatalf("a new status did not bring the mark back: %s", header())
	}
	send(app, sessionsLoadedMsg{groups: groups, focused: wm.ForSession("w1")})
	if v.unseen(*v.sessionByID("w1")) {
		t.Fatal("focusing the window did not clear the mark")
	}
}

// / filters as it is typed, over every session, history included; Enter
// keeps the filter, Esc drops it.
func TestTreeFilter(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	press(app, "/", "w", "e", "b")
	if got := keysText(app); got != "p:/home/u/initech-web s:w1" {
		t.Fatalf("filter web: rows = %s", got)
	}
	if cursorKey(app) != "s:w1" {
		t.Errorf("the cursor is not on the first match: %s", cursorKey(app))
	}
	press(app, "enter")
	if v.filtering || v.filterText != "web" || !strings.Contains(app.View(), "/web") {
		t.Fatalf("enter must keep the filter: filtering %v, text %q", v.filtering, v.filterText)
	}
	press(app, "esc")
	if v.filterText != "" || !strings.Contains(keysText(app), "sec:pinned") {
		t.Fatalf("esc must drop the filter: %s", keysText(app))
	}
	// A colon is text in the filter, not the command line.
	press(app, "/", "O", "P", "S", "-", "7")
	if app.commandMode || !strings.Contains(keysText(app), "g1") {
		t.Fatalf("filter OPS-7 does not find the old session: %s", keysText(app))
	}
	press(app, ":")
	if app.commandMode || v.filterText != "OPS-7:" {
		t.Fatalf("':' left the filter: command mode %v, filter %q", app.commandMode, v.filterText)
	}
	press(app, "esc")
	press(app, "/", "z", "z", "z", "enter")
	if !strings.Contains(app.View(), `no session matches "zzz"`) {
		t.Errorf("no match says nothing:\n%s", app.View())
	}
}

func TestTreeDescribeAndBack(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	selectRow(t, app, "s:a2")
	press(app, "d")
	if v.mode != modeDescribeSession || v.describedSession == nil || v.describedSession.ID != "a2" {
		t.Fatalf("d on a session: mode %d, described %v", v.mode, v.describedSession)
	}
	press(app, "esc")
	if v.mode != modeGroups || cursorKey(app) != "s:a2" {
		t.Fatalf("back from describe: mode %d, cursor %s", v.mode, cursorKey(app))
	}
	selectRow(t, app, "p:/home/u/acme-api")
	press(app, "d")
	if v.mode != modeDescribeGroup || v.describedGroup == nil || v.describedGroup.Path != "/home/u/acme-api" {
		t.Fatalf("d on a project: mode %d, described %v", v.mode, v.describedGroup)
	}
}

// D on a session asks to send it to the trash; a running one is refused.
func TestTreeDelete(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	selectRow(t, app, "s:a3")
	press(app, "D")
	if v.mode != modeConfirmDelete || v.pendingDelete == nil || v.pendingDelete.ID != "a3" {
		t.Fatalf("D on a3: mode %d, pending %v", v.mode, v.pendingDelete)
	}
	press(app, "n")
	if v.mode != modeGroups {
		t.Fatalf("after n: mode %d", v.mode)
	}
	selectRow(t, app, "s:a1")
	v.groups[0].Sessions[0].LivePID = 101
	for gi := range v.groups {
		for si := range v.groups[gi].Sessions {
			if v.groups[gi].Sessions[si].ID == "a1" {
				v.groups[gi].Sessions[si].LivePID = 101
			}
		}
	}
	press(app, "D")
	if v.mode != modeGroups || !strings.Contains(app.View(), "refusing to delete") {
		t.Fatalf("D on a live session: mode %d\n%s", v.mode, app.View())
	}
}

// s stars the session under the cursor; the number keys follow the order
// the stars were given in.
func TestTreeStarKeys(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	selectRow(t, app, "s:a1")
	press(app, "s")
	if !v.meta.IsStarred("a1") {
		t.Fatal("s must star the session")
	}
	if s := v.starredSession(1); s == nil || s.ID != "g1" {
		t.Fatalf("starred 1 = %v, want g1, starred first", s)
	}
	if s := v.starredSession(2); s == nil || s.ID != "a1" {
		t.Fatalf("starred 2 = %v, want a1", s)
	}
	if !strings.Contains(keysText(app), "pin:a1") {
		t.Fatalf("a1 is not pinned: %s", keysText(app))
	}
	press(app, "!") // Shift+1 unstars g1
	if v.meta.IsStarred("g1") {
		t.Fatal("Shift+1 must unstar the session with key 1")
	}
	if cmd := v.resumeStarred(1); cmd == nil {
		t.Fatal("1 must open the starred session")
	}
}

// Enter, w, S and D on a board row go to the boards feature.
func TestTreeBoardKeys(t *testing.T) {
	var got []string
	prev := boardHooks
	t.Cleanup(func() { boardHooks = prev })
	hook := func(name string) func(*App, activity.Board) tea.Cmd {
		return func(a *App, b activity.Board) tea.Cmd { got = append(got, name+" "+b.ID); return nil }
	}
	RegisterBoards(BoardHooks{Open: hook("open"), ToggleSaved: hook("save"), Suspend: hook("suspend"), Delete: hook("delete")})

	app := newActivityApp(t, 160, 45, suspendedBoard)
	key := "b:b9@/home/u/acme-api"
	selectRow(t, app, key)
	if i := tree.Index(app.Sessions().treeRows, key); app.Sessions().treeRows[i-1].Key != "p:/home/u/acme-api" {
		t.Fatalf("the board does not come first in its project: %s", keysText(app))
	}
	for _, k := range []string{"enter", "w", "S", "D"} {
		pressRun(app, k)
	}
	if want := "open b9,save b9,suspend b9,delete b9"; strings.Join(got, ",") != want {
		t.Fatalf("hooks = %v, want %s", got, want)
	}
	selectRow(t, app, "s:a3")
	pressRun(app, "w")
	if !strings.Contains(app.View(), "w saves a board: move to its row") {
		t.Errorf("w on a session says nothing:\n%s", app.View())
	}
}

// :activity switches between now and all, and the choice is kept;
// :activity <time> sets how long closed sessions stay.
func TestTreeActivityCommand(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	typeCommand(app, "activity")
	if !v.showAll || strings.Contains(keysText(app), "sec:history") || !strings.Contains(keysText(app), "s:a4") {
		t.Fatalf(":activity must list every session in its project: %s", keysText(app))
	}
	if meta, err := metadata.Load(); err != nil || !meta.ShowAll() {
		t.Fatalf("all mode not saved (err %v)", err)
	}
	if !strings.Contains(app.View(), " all ") {
		t.Errorf("title does not say all:\n%s", app.View())
	}
	typeCommand(app, "activity")
	if v.showAll || !strings.Contains(keysText(app), "sec:history") {
		t.Fatalf(":activity again must go back to now: %s", keysText(app))
	}
	typeCommand(app, "activity 12h")
	if strings.Contains(keysText(app), "s:a3") {
		t.Fatalf(":activity 12h keeps a3, closed 26h ago: %s", keysText(app))
	}
	typeCommand(app, "activity 3 days")
	if !strings.Contains(app.View(), ":activity <time: 12h, 3d, 1w") {
		t.Errorf("a bad time gives no usage:\n%s", app.View())
	}
}

func TestTreeConfig(t *testing.T) {
	no := false
	cfg := config.Default()
	cfg.Activity = config.ActivityConfig{ClosedIdle: "2d", OpenIdle: "90s", ShowStarred: &no}
	app := newActivityAppWith(t, cfg, 160, 45)
	// a1 last wrote 1m ago and stays; a2 and w1 are 2m idle; a3 closed 26h
	// ago is within 2d; g1 is starred but 30d old.
	if got := keysText(app); got != "p:/home/u/acme-api s:a1 s:a3 sec:history" {
		t.Fatalf("rows = %s", got)
	}
}

// With more rows than lines, the tree scrolls so the cursor stays on
// screen, and the title says where it is.
func TestTreeScrolls(t *testing.T) {
	app := newActivityApp(t, 100, 24)
	v := app.Sessions()
	var more []domain.SessionSummary
	for i := 0; i < 12; i++ {
		more = append(more, domain.SessionSummary{
			ID: "x" + string(rune('a'+i)), Cwd: "/home/u/proj-" + string(rune('a'+i)),
			Title: "task " + string(rune('a'+i)), LastActivity: activityNow.Add(-time.Duration(i+1) * time.Hour),
		})
	}
	send(app, sessionsLoadedMsg{groups: domain.BuildGroups(append(activitySessions(), more...), "/home/u", nil)})
	for i := range v.treeRows {
		view := app.View()
		if !strings.Contains(view, cursorMark) {
			t.Fatalf("row %d is under the cursor but not on screen:\n%s", i+1, view)
		}
		if want := "↕ " + strconv.Itoa(i+1) + "/"; !strings.Contains(view, want) {
			t.Fatalf("row %d: title lacks %q", i+1, want)
		}
		press(app, "j")
	}
	press(app, "g")
	app.View()
	if v.treeIdx != 0 || v.treeOffset != 0 {
		t.Fatalf("g: index %d offset %d, want the top", v.treeIdx, v.treeOffset)
	}
}

// With nothing to list, the tree says why.
func TestTreeEmpty(t *testing.T) {
	no := false
	cfg := config.Default()
	cfg.Activity = config.ActivityConfig{OpenIdle: "30s", ShowStarred: &no, ShowClosed: &no}
	app := newActivityAppWith(t, cfg, 116, 29)
	if got := keysText(app); got != "sec:history" {
		t.Fatalf("rows = %s, want the history alone", got)
	}
	if view := ansi.Strip(app.View()); !strings.Contains(view, "History · 6 left out") {
		t.Fatalf("the history is not shown:\n%s", view)
	}
}

// Projects below a client root hang from the client; the others are rows
// of their own.
func TestTreeClients(t *testing.T) {
	cfg := config.Default()
	cfg.Clients.Roots = []string{"/home/u/clientes/*"}
	app := newActivityAppWith(t, cfg, 160, 45)
	at := func(d time.Duration) time.Time { return activityNow.Add(-d) }
	sessions := []domain.SessionSummary{
		{ID: "c1", Cwd: "/home/u/clientes/acme/api", Title: "one", Live: true, LastActivity: at(time.Minute)},
		{ID: "c2", Cwd: "/home/u/clientes/acme/web", Title: "two", LastActivity: at(time.Hour)},
		{ID: "c3", Cwd: "/home/u/solo", Title: "three", LastActivity: at(2 * time.Hour)},
	}
	send(app, sessionsLoadedMsg{groups: domain.BuildGroups(sessions, "/home/u", nil)})
	want := "c:acme p:/home/u/clientes/acme/api s:c1 p:/home/u/clientes/acme/web s:c2 p:/home/u/solo s:c3"
	if got := keysText(app); got != want {
		t.Fatalf("rows = %s\nwant   %s", got, want)
	}
	if !strings.Contains(app.View(), "ACME") {
		t.Errorf("client row not drawn:\n%s", app.View())
	}
	// :new on the client starts a project next to its projects.
	selectRow(t, app, "c:acme")
	v := app.Sessions()
	if dir := clientDir(*v.treeCursor(), v.treeRows); dir != "/home/u/clientes/acme" {
		t.Errorf("client folder = %q", dir)
	}
	typeCommand(app, "new")
	if v.mode != modeNew || v.newAskingType || v.newAskingTask || v.newTargetProject != nil {
		t.Errorf(":new on a client must ask for a project: type %v, task %v, target %v", v.newAskingType, v.newAskingTask, v.newTargetProject)
	}
}

func TestCostText(t *testing.T) {
	for usd, want := range map[float64]string{0.083: "$0.08", 3.1: "$3.10", 112.4: "$112"} {
		if got := costText(usd); got != want {
			t.Errorf("costText(%v) = %q, want %q", usd, got, want)
		}
	}
}
