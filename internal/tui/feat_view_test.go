package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func openViewOn(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111") // acme-api, session 1111
	app.commandMode = false
	cmd := app.execCommand("view")
	if cmd == nil || app.Overlay() == nil {
		t.Fatal(":view did not open an overlay")
	}
	send(app, cmd())
	return app
}

func TestViewOverlaySnapshot(t *testing.T) {
	app := openViewOn(t)
	snapshot(t, app, "view")
	view := app.View()
	for _, want := range []string{"> Add retries to the nightly ETL job.", "exponential backoff", "⚙ Bash  pytest etl/ -q", "! Interrupted by user", "reasoning collapsed"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q", want)
		}
	}
	if strings.Contains(view, "subagent note") {
		t.Error("sidechain text shown in the conversation")
	}
}

func TestViewSearch(t *testing.T) {
	app := openViewOn(t)
	o := app.Overlay().(*viewOverlay)

	press(app, "/")
	if !o.CapturingText() {
		t.Fatal("/ did not start a search")
	}
	// While typing, ":" and "q" are text, not commands.
	press(app, ":", "q")
	if app.commandMode || app.Overlay() == nil || o.input.Value() != ":q" {
		t.Fatalf("keys leaked out of the search input: query=%q", o.input.Value())
	}
	press(app, "backspace", "backspace")
	for _, r := range "README" {
		press(app, string(r))
	}
	press(app, "enter")
	if view := app.View(); len(o.matches) != 1 || !strings.Contains(view, `match 1 of 1 for "README"`) {
		t.Fatalf("search for README: matches=%v\n%s", o.matches, app.View())
	}
	// "pytest" only occurs in a tool command, which search skips.
	press(app, "/")
	for _, r := range "pytest" {
		press(app, string(r))
	}
	press(app, "enter")
	if view := app.View(); len(o.matches) != 0 || !strings.Contains(view, `no match for "pytest"`) {
		t.Errorf("tool lines must not match: %v", o.matches)
	}
	// Case-insensitive, several matches, n wraps around.
	press(app, "/")
	for _, r := range "RETR" {
		press(app, string(r))
	}
	press(app, "enter")
	_ = app.View()
	if len(o.matches) < 2 {
		t.Fatalf("want several matches for retr, got %v", o.matches)
	}
	first := o.match
	for range o.matches {
		press(app, "n")
	}
	if o.match != first {
		t.Errorf("n did not wrap around: %d -> %d", first, o.match)
	}
	press(app, "N")
	if o.match == first {
		t.Error("N did not move to the previous match")
	}

	press(app, "esc")
	if app.Overlay() == nil || o.query != "" {
		t.Fatal("first esc must clear the search and stay")
	}
	press(app, "esc")
	if app.Overlay() != nil {
		t.Fatal("second esc must close :view")
	}
}

func TestViewScrollAndThinking(t *testing.T) {
	app := openViewOn(t)
	o := app.Overlay().(*viewOverlay)
	send(app, tea.WindowSizeMsg{Width: 100, Height: 26}) // short screen: must scroll
	_ = app.View()
	if o.maxTop() == 0 {
		t.Fatalf("expected more lines (%d) than rows (%d)", len(o.lines), o.bodyRows)
	}
	if !o.atEnd || o.top != o.maxTop() {
		t.Error("the view must open at the end of the conversation")
	}
	press(app, "g")
	if o.top != 0 || !strings.Contains(app.View(), "> Add retries to the nightly ETL job.") {
		t.Error("g did not go to the top")
	}
	press(app, "k")
	if o.top != 0 {
		t.Error("scrolled above the first line")
	}
	press(app, "G", "j")
	_ = app.View()
	if o.top != o.maxTop() {
		t.Error("scrolled past the last line")
	}

	press(app, "g", "t")
	view := app.View()
	if !strings.Contains(view, "The job has no retry policy.") || strings.Contains(view, "reasoning collapsed") {
		t.Errorf("t did not expand the reasoning:\n%s", view)
	}
}

func TestViewKeyAndGuard(t *testing.T) {
	app := newTestApp(t)
	press(app, "v")
	if app.Overlay() != nil || !strings.Contains(app.View(), "needs a session under the cursor") {
		t.Error("v in the project list must warn, not open")
	}
	selectSessionPrefix(t, app, "2222")
	press(app, "v")
	if app.Overlay() == nil {
		t.Error("v in the session list must open :view")
	}
}
