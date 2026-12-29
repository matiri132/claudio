package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/status"
)

func TestStatusGlyphsAndGroupPriority(t *testing.T) {
	sess := func(st string, live bool) domain.SessionSummary {
		return domain.SessionSummary{Status: st, Live: live}
	}
	cases := []struct {
		s    domain.SessionSummary
		want string
	}{
		{sess(domain.StatusWaiting, true), waitingGlyph},
		{sess(domain.StatusWorking, true), workingGlyph},
		{sess(domain.StatusDone, true), doneGlyph},
		{sess(domain.StatusIdle, true), liveGlyph},
		{sess("", true), liveGlyph},
		{sess("", false), idleGlyph},
	}
	for _, c := range cases {
		if got := sessionMarker(c.s); got != c.want {
			t.Errorf("sessionMarker(%q, live=%v) = %q, want %q", c.s.Status, c.s.Live, got, c.want)
		}
	}

	g := domain.Group{LiveSessions: 3, Sessions: []domain.SessionSummary{
		sess(domain.StatusDone, true), sess(domain.StatusWorking, true), sess(domain.StatusWaiting, true),
	}}
	if got := groupMarker(g); got != waitingGlyph {
		t.Errorf("group with a waiting session = %q, want %q", got, waitingGlyph)
	}
	g.Sessions = g.Sessions[:2]
	if got := groupMarker(g); got != workingGlyph {
		t.Errorf("group with working+done = %q, want %q", got, workingGlyph)
	}
	if got := groupMarker(domain.Group{LiveSessions: 1}); got != liveGlyph {
		t.Errorf("live group without status = %q, want %q", got, liveGlyph)
	}
	if got := groupMarker(domain.Group{}); got != " " {
		t.Errorf("idle group = %q, want a space", got)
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
	// A project with a live session sorts first, so acme-api is row 0.
	if view := app.View(); !strings.Contains(view, "│ "+waitingGlyph+" ") {
		t.Errorf("project list does not show the waiting glyph on the project:\n%s", view)
	}
	press(app, "enter")
	if view := app.View(); !strings.Contains(view, "│ "+waitingGlyph+" ") {
		t.Errorf("session list does not show the waiting glyph:\n%s", view)
	}
	press(app, "d")
	if view := app.View(); !strings.Contains(view, "Activity:") || !strings.Contains(view, "waiting for your answer") {
		t.Errorf("describe card does not show the activity:\n%s", view)
	}
}
