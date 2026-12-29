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
)

var activityNow = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func pct(f float64) *float64 { return &f }

// activitySessions is a small desk: two projects with work in flight, an
// old starred session and an old one that must stay out of the panel.
func activitySessions() []domain.SessionSummary {
	at := func(d time.Duration) time.Time { return activityNow.Add(-d) }
	return []domain.SessionSummary{
		{ID: "a1", Cwd: "/home/u/acme-api", Title: "ACME-118 ACME-121 nightly ETL retries", CustomTitle: "ACME-118 ACME-121 nightly ETL retries",
			Tickets: []string{"ACME-118", "ACME-121"}, Live: true, Status: domain.StatusWorking, StatusSince: at(3 * time.Minute),
			LastActivity: at(time.Minute), ContextPct: pct(62)},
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

func TestActivitySnapshots(t *testing.T) {
	board := activity.Board{Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-2 * time.Hour), State: "suspended", Since: activityNow.Add(-5 * time.Hour), Workspaces: []string{"3"}, Note: "ws 3 · 3 sessions"}
	t.Run("activity_160", func(t *testing.T) {
		app := newActivityApp(t, 160, 45, board)
		snapshot(t, app, "activity_160")
	})
	t.Run("activity_100", func(t *testing.T) {
		app := newActivityApp(t, 100, 40, board)
		snapshot(t, app, "activity_100")
	})
	t.Run("activity_focused", func(t *testing.T) {
		app := newActivityApp(t, 120, 40, board)
		press(app, "tab", "j")
		snapshot(t, app, "activity_focused")
	})
}

// The view never grows past the terminal, whatever the panel holds.
func TestActivityFitsTheTerminal(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {120, 30}, {100, 24}, {80, 20}, {60, 14}} {
		app := newActivityApp(t, size[0], size[1])
		if got := len(strings.Split(app.View(), "\n")); got > size[1] {
			t.Errorf("%dx%d: view has %d lines", size[0], size[1], got)
		}
		for i, l := range strings.Split(app.View(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%dx%d: line %d is %d cells wide", size[0], size[1], i, w)
			}
		}
	}
}

func cardTitles(app *App) []string {
	var out []string
	for _, it := range app.Sessions().activityItemsCache {
		if it.entry.Session != nil {
			out = append(out, it.entry.Session.ID)
		} else {
			out = append(out, "board:"+it.entry.Board.Name)
		}
	}
	return out
}

func TestActivityListsOpenRecentAndStarred(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	got := strings.Join(cardTitles(app), " ")
	// acme-api first (open, newest), then initech-web (open), then
	// globex-infra for its starred session; a4 is too old to show.
	if want := "a1 a2 a3 w1 g1"; got != want {
		t.Fatalf("cards = %q, want %q", got, want)
	}
	if s := app.Sessions().activityStarred(1); s == nil || s.ID != "g1" {
		t.Fatalf("starred 1 = %v, want g1", s)
	}
}

func TestActivityTabMovesTheFocus(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	if v.CursorSession() != nil {
		t.Fatal("project list focused: no session under the cursor")
	}
	press(app, "tab")
	if !v.activityFocus || v.table.Focused() {
		t.Fatalf("after tab: panel focus %v, list focus %v", v.activityFocus, v.table.Focused())
	}
	if s := v.CursorSession(); s == nil || s.ID != "a1" {
		t.Fatalf("first card = %v, want a1", s)
	}
	press(app, "j") // down from acme-api's row to initech-web
	if s := v.CursorSession(); s == nil || s.ID != "w1" {
		t.Fatalf("card below a1 = %v, want w1", s)
	}
	if g := v.CursorGroup(); g == nil || g.Path != "/home/u/initech-web" {
		t.Fatalf("project of the card = %v, want initech-web", g)
	}
	// A refresh keeps the selection on the same session.
	send(app, sessionsLoadedMsg{groups: domain.BuildGroups(activitySessions(), "/home/u", nil)})
	if s := v.CursorSession(); s == nil || s.ID != "w1" {
		t.Fatalf("after refresh = %v, want w1", s)
	}
	press(app, "esc")
	if v.activityFocus || !v.table.Focused() {
		t.Fatal("esc must give the focus back to the project list")
	}
}

func TestActivityDescribeAndBack(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	press(app, "tab", "l", "d")
	if v.mode != modeDescribeSession || v.describedSession == nil || v.describedSession.ID != "a2" {
		t.Fatalf("d on a card: mode %d, described %v", v.mode, v.describedSession)
	}
	press(app, "esc")
	if v.mode != modeGroups || !v.activityFocus {
		t.Fatalf("back from describe: mode %d, panel focus %v", v.mode, v.activityFocus)
	}
}

func TestActivityDeleteGoesThroughTheProject(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	press(app, "tab", "l", "l") // a3, closed
	typeCommand(app, "delete")
	if v.mode != modeConfirmDelete || v.pendingDelete == nil || v.pendingDelete.ID != "a3" {
		t.Fatalf("delete from the panel: mode %d, pending %v", v.mode, v.pendingDelete)
	}
	press(app, "n")
	if v.mode != modeDetail || v.selected == nil || v.selected.Path != "/home/u/acme-api" {
		t.Fatalf("after cancel: mode %d, project %v", v.mode, v.selected)
	}
}

func TestActivityStarKeys(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	press(app, "tab", "s") // star a1
	if !v.meta.IsStarred("a1") {
		t.Fatal("s on a card must star its session")
	}
	// a1 is first in display order, so it takes key 1 and g1 moves to 2.
	if s := v.activityStarred(1); s == nil || s.ID != "a1" {
		t.Fatalf("starred 1 = %v, want a1", s)
	}
	press(app, "!") // Shift+1 unstars a1
	if v.meta.IsStarred("a1") {
		t.Fatal("Shift+1 must unstar the session with key 1")
	}
	if cmd := v.resumeStarred(1); cmd == nil {
		t.Fatal("1 must open the starred session")
	}
}

func TestActivityBoardsAreOpenedByTheirFeature(t *testing.T) {
	var opened string
	prev := boardHooks
	t.Cleanup(func() { boardHooks = prev })
	RegisterBoards(BoardHooks{Open: func(a *App, b activity.Board) tea.Cmd { opened = b.Name; return nil }})

	board := activity.Board{Name: "sprint-42", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-time.Hour)}
	app := newActivityApp(t, 160, 45, board)
	v := app.Sessions()
	press(app, "tab", "l", "l") // a1 a2, then the board on the right
	if it := v.activityCursor(); it == nil || it.entry.Board == nil {
		t.Fatalf("fourth card is not the board: %v", cardTitles(app))
	}
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter on a board returns no command")
	}
	app.Update(cmd())
	if opened != "sprint-42" {
		t.Fatalf("opened %q, want sprint-42", opened)
	}
}

// B folds every board into a square of its project's colour, and back;
// the choice is kept in the metadata.
func TestActivityBoardsMinimizeTogether(t *testing.T) {
	acme := activity.Board{Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 2, SavedAt: activityNow.Add(-time.Minute),
		State: "open", Workspaces: []string{"3: api", "5"}, Note: "ws 3: api, 5 · 2 sessions"}
	web := activity.Board{Name: "initech-web", Projects: []string{"/home/u/initech-web"}, Sessions: 1, SavedAt: activityNow.Add(-time.Minute),
		State: "suspended", Since: activityNow.Add(-time.Hour), Workspaces: []string{"7"}, Note: "ws 7 · 1 session"}
	app := newActivityApp(t, 160, 45, acme, web)
	v := app.Sessions()
	press(app, "tab")
	if view := app.View(); !strings.Contains(view, "board acme-api") || !strings.Contains(view, "board initech-web") || !strings.Contains(view, "╭") {
		t.Fatalf("framed board cards not drawn:\n%s", view)
	}
	press(app, "B")
	if !v.meta.BoardsMinimized() {
		t.Fatal("B did not minimize the boards")
	}
	view := app.View()
	if strings.Contains(view, "board acme-api") || strings.Contains(view, "board initech-web") {
		t.Fatalf("a minimized board is still a card:\n%s", view)
	}
	if !strings.Contains(view, "ws 3·5") || !strings.Contains(view, "▦ ‖") {
		t.Fatalf("squares lack their workspaces or the suspended mark:\n%s", view)
	}
	snapshot(t, app, "activity_board_min")
	if meta, err := metadata.Load(); err != nil || !meta.BoardsMinimized() {
		t.Fatalf("minimized boards not saved (err %v)", err)
	}
	press(app, "B")
	if v.meta.BoardsMinimized() || !strings.Contains(app.View(), "board initech-web") {
		t.Fatalf("B did not expand the boards:\n%s", app.View())
	}
}

func TestActivityBWithoutBoards(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	press(app, "tab", "B")
	if !strings.Contains(app.View(), "no board in the activity panel") {
		t.Errorf("B without boards says nothing:\n%s", app.View())
	}
}

// The arrows and hjkl move to the nearest card on screen. At 160 columns
// acme-api has a1 a2 on its first row, a3 below them and its board framed
// on the right across both rows; initech-web's w1 comes next.
func TestActivityArrowsMoveByPosition(t *testing.T) {
	board := activity.Board{Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-time.Minute), State: "open"}
	app := newActivityApp(t, 160, 45, board)
	v := app.Sessions()
	at := func() string {
		it := v.activityCursor()
		switch {
		case it == nil:
			return "none"
		case it.entry.Board != nil:
			return "board"
		}
		return it.entry.Session.ID
	}
	press(app, "tab")
	for _, step := range []struct{ key, want string }{
		{"h", "a1"}, // left edge: stays
		{"l", "a2"},
		{"right", "board"},
		{"l", "board"}, // right edge
		{"left", "a2"},
		{"j", "a3"},
		{"l", "board"}, // the board spans a3's row too
		{"j", "w1"},
		{"k", "a3"}, // up to the card nearest in column
		{"up", "a1"},
		{"k", "a1"}, // top edge
		{"down", "a3"},
		{"down", "w1"},
		{"j", "g1"},
	} {
		press(app, step.key)
		if got := at(); got != step.want {
			t.Fatalf("%s: cursor on %s, want %s\n%s", step.key, got, step.want, app.View())
		}
	}
}

// Moving up into a project whose board frame is taller than its sessions
// lands on the card in the same column, not on the board because its frame
// ends lower (initech-web: w1 on one row, its board on two).
func TestActivityUpKeepsTheColumnPastATallBoard(t *testing.T) {
	board := activity.Board{Name: "initech-web", Projects: []string{"/home/u/initech-web"}, Sessions: 1, SavedAt: activityNow.Add(-time.Minute), State: "open"}
	app := newActivityApp(t, 160, 45, board)
	v := app.Sessions()
	press(app, "tab", "G") // g1, globex-infra, no board
	if s := v.CursorSession(); s == nil || s.ID != "g1" {
		t.Fatalf("G = %v, want g1", s)
	}
	press(app, "k")
	if it := v.activityCursor(); it == nil || it.entry.Session == nil || it.entry.Session.ID != "w1" {
		t.Fatalf("k from g1 landed on %+v, want w1\n%s", it, app.View())
	}
	press(app, "k")
	if s := v.CursorSession(); s == nil || s.ID != "a1" {
		t.Fatalf("k from w1 = %v, want a1", s)
	}
	press(app, "j", "j")
	if s := v.CursorSession(); s == nil || s.ID != "g1" {
		t.Fatalf("j j from a1 = %v, want g1", s)
	}
}

// From a board, up and down go to the board of the next project when it
// has one, even when that project has more rows of sessions.
func TestActivityBoardsStackVertically(t *testing.T) {
	acme := activity.Board{Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-time.Minute), State: "open"}
	web := activity.Board{Name: "initech-web", Projects: []string{"/home/u/initech-web"}, Sessions: 1, SavedAt: activityNow.Add(-time.Minute), State: "open"}
	app := newActivityApp(t, 160, 45, acme, web)
	v := app.Sessions()
	press(app, "tab", "l", "l") // a1 a2, then acme-api's board
	board := func() string {
		if it := v.activityCursor(); it != nil && it.entry.Board != nil {
			return it.entry.Board.Name
		}
		return "a session"
	}
	if got := board(); got != "acme-api" {
		t.Fatalf("l l from a1 = %s, want the acme-api board", got)
	}
	press(app, "j")
	if got := board(); got != "initech-web" {
		t.Fatalf("j from acme-api's board = %s, want initech-web's", got)
	}
	press(app, "k")
	if got := board(); got != "acme-api" {
		t.Fatalf("k from initech-web's board = %s, want acme-api's", got)
	}
	press(app, "j", "j") // past initech-web, globex-infra has no board
	if s := v.CursorSession(); s == nil || s.ID != "g1" {
		t.Fatalf("j from the last board = %v, want g1", s)
	}
}

// [activity] in config.toml: open sessions idle past open_idle leave the
// panel, show_starred = false drops the old starred one, and :activity 12h
// narrows the closed ones until exit.
func TestActivityConfig(t *testing.T) {
	no := false
	cfg := config.Default()
	cfg.Activity = config.ActivityConfig{ClosedIdle: "2d", OpenIdle: "90s", ShowStarred: &no}
	app := newActivityAppWith(t, cfg, 160, 45)
	// a1 last wrote 1m ago and stays; a2 and w1 are 2m idle; a3 closed 26h
	// ago is within 2d; g1 is starred but 30d old.
	if got := strings.Join(cardTitles(app), " "); got != "a1 a3" {
		t.Fatalf("cards = %q, want a1 a3", got)
	}
	if title := ansi.Strip(app.View()); !strings.Contains(title, "open (idle < 1m30s) · closed < 2d") {
		t.Errorf("title does not say what the panel lists:\n%s", title)
	}
	typeCommand(app, "activity 12h")
	if got := strings.Join(cardTitles(app), " "); got != "a1" {
		t.Fatalf(":activity 12h cards = %q, want a1", got)
	}
	typeCommand(app, "activity 3 days")
	if !strings.Contains(app.View(), ":activity <time: 12h, 3d, 1w") {
		t.Errorf("a bad time gives no usage:\n%s", app.View())
	}
}

func TestActivityCommand(t *testing.T) {
	app := newActivityApp(t, 160, 45)
	v := app.Sessions()
	typeCommand(app, "activity 0")
	if got := strings.Join(cardTitles(app), " "); got != "a1 a2 w1 g1" {
		t.Fatalf(":activity 0 cards = %q, want the open and starred ones", got)
	}
	typeCommand(app, "activity")
	if !v.hideActivity || v.activityRows() != 0 || strings.Contains(app.View(), "Activity") {
		t.Fatal(":activity must hide the panel")
	}
	if !strings.Contains(strings.SplitN(app.View(), "\n", 2)[0], "★ 1") {
		t.Fatal("a hidden panel with starred sessions shows the ★ count in the header")
	}
	press(app, "tab")
	if v.activityFocus {
		t.Fatal("tab must not focus a hidden panel")
	}
	typeCommand(app, "activity")
	if v.hideActivity || v.activityRows() == 0 {
		t.Fatal(":activity again must show the panel")
	}
}

// With more cards than rows, the panel scrolls so the selected card stays
// on screen, and the title says where the selection is.
func TestActivityScrollsToTheSelection(t *testing.T) {
	app := newActivityApp(t, 100, 34)
	v := app.Sessions()
	var more []domain.SessionSummary
	for i := 0; i < 12; i++ {
		more = append(more, domain.SessionSummary{
			ID: "x" + string(rune('a'+i)), Cwd: "/home/u/proj-" + string(rune('a'+i)),
			Title: "task " + string(rune('a'+i)), LastActivity: activityNow.Add(-time.Duration(i+1) * time.Hour),
		})
	}
	send(app, sessionsLoadedMsg{groups: domain.BuildGroups(append(activitySessions(), more...), "/home/u", nil)})
	press(app, "tab")
	for i := 0; i < len(v.activityItemsCache); i++ {
		view := app.View()
		if !strings.Contains(view, cardSel) {
			t.Fatalf("card %d is selected but not on screen", i+1)
		}
		if want := "↕ " + strconv.Itoa(i+1) + "/"; !strings.Contains(view, want) {
			t.Fatalf("card %d: title lacks %q", i+1, want)
		}
		v.moveActivity(1) // every card in turn
	}
	press(app, "g")
	app.View() // the offset follows the selection when the panel is drawn
	if v.activityIdx != 0 || v.activityOffset != 0 {
		t.Fatalf("g: index %d offset %d, want the top", v.activityIdx, v.activityOffset)
	}
}

// With nothing to list, the panel still shows and says why, instead of
// leaving the screen as if it were off.
func TestActivityEmptyPanelShows(t *testing.T) {
	no := false
	cfg := config.Default()
	cfg.Activity = config.ActivityConfig{OpenIdle: "30s", ShowStarred: &no, ShowClosed: &no}
	app := newActivityAppWith(t, cfg, 116, 29)
	if got := cardTitles(app); len(got) != 0 {
		t.Fatalf("cards = %v, want none", got)
	}
	view := ansi.Strip(app.View())
	if app.Sessions().activityRows() == 0 || !strings.Contains(view, "Activity") || !strings.Contains(view, "nothing open") {
		t.Fatalf("the empty panel is hidden:\n%s", view)
	}
}
