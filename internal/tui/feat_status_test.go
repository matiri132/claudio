package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/status"
)

func TestStatusGlyphs(t *testing.T) {
	for st, want := range map[string]string{
		domain.StatusWaiting: waitingGlyph,
		domain.StatusWorking: workingGlyph,
		domain.StatusDone:    doneGlyph,
		domain.StatusIdle:    "",
		"":                   "",
	} {
		if got := statusGlyph(st); got != want {
			t.Errorf("statusGlyph(%q) = %q, want %q", st, got, want)
		}
	}
}

// End to end over the fixtures: a status file exists for a session, but the
// session has no live process, so the list must not claim it is waiting.
func TestStatusOfDeadSessionIsNotShown(t *testing.T) {
	app := newTestApp(t)
	if err := os.MkdirAll(status.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	if err := os.WriteFile(filepath.Join(status.Dir(), id), []byte("waiting\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	send(app, loadSessionsCmd(nil)())
	view := app.View()
	if strings.Contains(view, "needs you") {
		t.Errorf("header reports a waiting session that is not running:\n%s", view)
	}
}

// With a live session the status reaches the list, the bar and the card.
func TestStatusOfLiveSessionIsShown(t *testing.T) {
	saved := sessionEnrichers
	t.Cleanup(func() { sessionEnrichers = saved })
	// Mark the fixture session live before the status enricher runs, the
	// way markLive does for a real process.
	sessionEnrichers = append([]SessionEnricher{func(ss []domain.SessionSummary) {
		for i := range ss {
			if strings.HasPrefix(ss[i].ID, "1111") {
				ss[i].Live = true
			}
		}
	}}, sessionEnrichers...)

	app := newTestApp(t)
	_ = os.MkdirAll(status.Dir(), 0o755)
	id := "11111111-1111-4111-8111-111111111111"
	_ = os.WriteFile(filepath.Join(status.Dir(), id), []byte("waiting\n"), 0o644)
	send(app, loadSessionsCmd(nil)())

	if view := app.View(); !strings.Contains(view, waitingGlyph+" 1 needs you") {
		t.Errorf("header does not count the waiting session:\n%s", view)
	}
	// The project row carries the most urgent status of its sessions, so
	// it shows even when the project is folded.
	selectRow(t, app, "p:/home/u/acme-api")
	press(app, "h")
	if line := lineWith(app.View(), "acme-api"); !strings.Contains(line, waitingGlyph+" ") {
		t.Errorf("project row does not show the waiting glyph: %q", line)
	}
	press(app, "l")
	if view := app.View(); !strings.Contains(view, waitingGlyph+" needs you") {
		t.Errorf("session row does not show the waiting status:\n%s", view)
	}
	selectSessionPrefix(t, app, "1111")
	press(app, "d")
	if view := app.View(); !strings.Contains(view, "Activity:") || !strings.Contains(view, "waiting for your answer") {
		t.Errorf("describe card does not show the activity:\n%s", view)
	}
}

// lineWith is the first line of view that contains text.
func lineWith(view, text string) string {
	for _, l := range strings.Split(view, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}
