package tui

import (
	"strings"
	"testing"
	"time"
)

// The pinned clock of the snapshot tests is 2026-11-23, a day with no
// messages in the fixtures. Move it to the 20th, when session 1111 ran:
// 7 distinct messages x 10,000 tokens.
func TestHeaderShowsTodaysTokens(t *testing.T) {
	app := newTestApp(t)
	if !strings.Contains(app.View(), "today 0 tok") {
		t.Fatal("header has no tokens of today")
	}
	if !strings.Contains(app.View(), "0 tok") {
		t.Errorf("a day without messages must read 0 tok:\n%s", app.View())
	}

	timeNow = func() time.Time { return time.Date(2026, 11, 20, 23, 0, 0, 0, time.UTC) }
	send(app, loadSessionsCmd(nil)())
	if !strings.Contains(app.View(), "70.0k tok") {
		t.Errorf("header does not show the deduplicated total of 2026-11-20 (70.0k):\n%s", app.View())
	}
}
