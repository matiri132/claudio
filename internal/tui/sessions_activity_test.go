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
	home := testkit.Home(t)
	prevNow := timeNow
	timeNow = func() time.Time { return activityNow }
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	// The banner's "Today" comes from an enricher this helper skips: start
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
	app := New(config.Default(), meta)
	send(app, tea.WindowSizeMsg{Width: width, Height: height})
	groups := domain.BuildGroups(activitySessions(), home, nil)
	send(app, sessionsLoadedMsg{groups: groups, boards: boards})
	return app
}

func TestActivitySnapshots(t *testing.T) {
	board := activity.Board{Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-2 * time.Hour), State: "suspended", Since: activityNow.Add(-5 * time.Hour), Note: "ws 3 · 3 sessions"}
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
	press(app, "j", "j", "j")
	if s := v.CursorSession(); s == nil || s.ID != "w1" {
		t.Fatalf("fourth card = %v, want w1", s)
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
	press(app, "tab", "j", "d")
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
	press(app, "tab", "j", "j") // a3, closed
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
	prevList, prevOpen := boardLister, boardOpener
	t.Cleanup(func() { boardLister, boardOpener = prevList, prevOpen })
	RegisterBoards(nil, func(a *App, b activity.Board) tea.Cmd { opened = b.Name; return nil })

	board := activity.Board{Name: "sprint-42", Projects: []string{"/home/u/acme-api"}, Sessions: 3, SavedAt: activityNow.Add(-time.Hour)}
	app := newActivityApp(t, 160, 45, board)
	v := app.Sessions()
	press(app, "tab", "j", "j", "j") // a1 a2 a3 board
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
	if !strings.Contains(app.View(), "★: 1") {
		t.Fatal("a hidden panel with starred sessions shows the ★ count in the status bar")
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
		press(app, "j")
	}
	press(app, "g")
	app.View() // the offset follows the selection when the panel is drawn
	if v.activityIdx != 0 || v.activityOffset != 0 {
		t.Fatalf("g: index %d offset %d, want the top", v.activityIdx, v.activityOffset)
	}
}
