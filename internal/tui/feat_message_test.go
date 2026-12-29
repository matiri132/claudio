package tui

import (
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/inbox"
	"github.com/matiri132/claudio/internal/tree"
)

// sent records what sendMessage got, by pid, and fails the pids in fail.
type sent struct {
	mu   sync.Mutex
	text map[int]string
}

func stubSend(t *testing.T, fail map[int]error) *sent {
	t.Helper()
	s := &sent{text: map[int]string{}}
	old := sendMessage
	sendMessage = func(pid int, text string) error {
		if err := fail[pid]; err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.text[pid] = text
		return nil
	}
	t.Cleanup(func() { sendMessage = old })
	return s
}

// givePIDs gives every running session of the fixture a claude process:
// a1 101, a2 102, w1 105.
func givePIDs(app *App) {
	v := app.Sessions()
	pids := map[string]int{"a1": 101, "a2": 102, "w1": 105}
	for gi := range v.groups {
		for si := range v.groups[gi].Sessions {
			s := &v.groups[gi].Sessions[si]
			s.LivePID = pids[s.ID]
		}
	}
}

// focusCard puts the tree's cursor on the first row that matches,
// unfolding every row so none is hidden.
func focusCard(t *testing.T, app *App, match func(tree.Row) bool) {
	t.Helper()
	v := app.Sessions()
	for _, r := range v.treeRows {
		if r.Expandable && !r.Expanded {
			v.setFold(r.Key, true)
		}
	}
	for i, r := range v.treeRows {
		if match(r) {
			v.treeIdx, v.treeSel = i, r.Key
			return
		}
	}
	t.Fatalf("no such row in the tree: %v", rowKeys(app))
}

func onBoard(name string) func(tree.Row) bool {
	return func(r tree.Row) bool { return r.Board != nil && r.Board.Name == name }
}

func onSession(id string) func(tree.Row) bool {
	return func(r tree.Row) bool {
		return r.Session != nil && r.Session.ID == id && r.Kind == tree.Session && !strings.HasPrefix(r.Key, "pin:")
	}
}

func ctrlS(app *App) {
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	run(app, cmd)
}

var acmeBoard = activity.Board{ID: "b1", Name: "acme-api", Projects: []string{"/home/u/acme-api"}, Sessions: 4,
	SessionIDs: []string{"a1", "a2", "a3", "gone"}, SavedAt: activityNow.Add(-time.Minute), State: "open",
	Workspaces: []string{"3"}, Note: "ws 3 · 3 sessions"}

// M on a board writes one message, over several lines, to every open
// session of the board, and to no other session of its project.
func TestMessageBoard(t *testing.T) {
	got := stubSend(t, nil)
	app := newActivityApp(t, 160, 45, acmeBoard)
	givePIDs(app)
	focusCard(t, app, onBoard("acme-api"))
	pressRun(app, "M")

	o, ok := app.Overlay().(*messageOverlay)
	if !ok {
		t.Fatalf("M opened %T, want the message box", app.Overlay())
	}
	if ids := []string{o.msg.Recipients[0].ID, o.msg.Recipients[1].ID}; len(o.msg.Recipients) != 2 || ids[0] != "a1" || ids[1] != "a2" {
		t.Fatalf("recipients = %+v, want a1 and a2", o.msg.Recipients)
	}
	view := app.View()
	for _, want := range []string{"message ▸ board acme-api", "To the 2 open sessions of board acme-api:",
		"2 closed sessions of the board do not get it", "cannot approve a", "[ctrl+s] send"} {
		if !strings.Contains(view, want) {
			t.Fatalf("box lacks %q:\n%s", want, view)
		}
	}

	press(app, "r", "e", "b", "a", "s", "e", ":", "enter", "space", "t", "h", "e", "n")
	snapshot(t, app, "message_box")
	ctrlS(app)
	if app.Overlay() != nil {
		t.Fatal("the box stays open after sending")
	}
	want := map[int]string{101: "rebase:\n then", 102: "rebase:\n then"}
	if len(got.text) != 2 || got.text[101] != want[101] || got.text[102] != want[102] {
		t.Fatalf("sent %q, want %q", got.text, want)
	}
	if view := app.View(); !strings.Contains(view, "message sent to the 2 sessions of board acme-api") {
		t.Fatalf("no confirmation:\n%s", view)
	}
}

// A session card writes to the board that holds the session; outside any
// board, to that session alone.
func TestMessageFromSessionCard(t *testing.T) {
	stubSend(t, nil)
	app := newActivityApp(t, 160, 45, acmeBoard)
	givePIDs(app)
	focusCard(t, app, onSession("a3"))
	pressRun(app, "M")
	if o, ok := app.Overlay().(*messageOverlay); !ok || o.msg.Target != "board acme-api" {
		t.Fatalf("M on a session of acme-api opened %+v, want the board's box", app.Overlay())
	}
	press(app, "esc")
	if app.Overlay() != nil {
		t.Fatal("esc does not close the box")
	}

	focusCard(t, app, onSession("w1"))
	pressRun(app, "M")
	o, ok := app.Overlay().(*messageOverlay)
	if !ok || len(o.msg.Recipients) != 1 || o.msg.Recipients[0].ID != "w1" || o.msg.Board {
		t.Fatalf("M on w1 opened %+v, want a box for w1 alone", app.Overlay())
	}
	if !strings.Contains(app.View(), "To this session:") {
		t.Fatalf("box does not say it writes to one session:\n%s", app.View())
	}
}

// Nothing to write to: a closed session outside any board, a board with
// no open session.
func TestMessageNobodyToWriteTo(t *testing.T) {
	stubSend(t, nil)
	globex := activity.Board{Name: "globex-infra", Projects: []string{"/home/u/globex-infra"}, Sessions: 1,
		SessionIDs: []string{"g1"}, SavedAt: activityNow.Add(-time.Hour), State: "suspended"}
	app := newActivityApp(t, 160, 45, globex)
	givePIDs(app)
	focusCard(t, app, onSession("a3"))
	pressRun(app, "M")
	if app.Overlay() != nil || !strings.Contains(app.View(), "this session is closed") {
		t.Fatalf("M on a closed session: overlay %T\n%s", app.Overlay(), app.View())
	}
	focusCard(t, app, onBoard("globex-infra"))
	pressRun(app, "M")
	if app.Overlay() != nil || !strings.Contains(app.View(), "board globex-infra has no open session") {
		t.Fatalf("M on a board with nobody open: overlay %T\n%s", app.Overlay(), app.View())
	}
}

// An empty message is not sent; a session without an inbox is named.
func TestMessageEmptyAndFailures(t *testing.T) {
	got := stubSend(t, map[int]error{102: inbox.ErrNoInbox})
	app := newActivityApp(t, 160, 45, acmeBoard)
	givePIDs(app)
	focusCard(t, app, onBoard("acme-api"))
	pressRun(app, "M")
	ctrlS(app)
	if app.Overlay() == nil || len(got.text) != 0 || !strings.Contains(app.View(), "the message is empty") {
		t.Fatalf("an empty message: overlay %T, sent %v\n%s", app.Overlay(), got.text, app.View())
	}
	press(app, "h", "i")
	ctrlS(app)
	view := app.View()
	if len(got.text) != 1 || got.text[101] != "hi" {
		t.Fatalf("sent %v, want only a1", got.text)
	}
	if !strings.Contains(view, "message sent to 1 of 2 sessions") || !strings.Contains(view, "needs claude 2.1.224") {
		t.Fatalf("partial send not reported:\n%s", view)
	}
}
