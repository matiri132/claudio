package tui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/titles"
)

func TestTicketAndTitleCells(t *testing.T) {
	cases := []struct {
		s             domain.SessionSummary
		ticket, title string
	}{
		{domain.SessionSummary{Title: "generated"}, "", "generated"},
		{domain.SessionSummary{CustomTitle: "ACME-118 nightly ETL", Tickets: []string{"ACME-118"}}, "ACME-118", "nightly ETL"},
		{domain.SessionSummary{CustomTitle: "ACME-118 ACME-121 OPS-7 nightly ETL", Tickets: []string{"ACME-118", "ACME-121", "OPS-7"}}, "ACME-118 +2", "nightly ETL"},
		// Only tickets: the title cell must not be empty.
		{domain.SessionSummary{CustomTitle: "ACME-118", Tickets: []string{"ACME-118"}}, "ACME-118", "ACME-118"},
		// A very long key is cut, the count is kept.
		{domain.SessionSummary{CustomTitle: "ABCDEFGHIJ-1234567 OPS-1 x", Tickets: []string{"ABCDEFGHIJ-1234567", "OPS-1"}}, "ABCDEFGHIJ-1… +1", "x"},
	}
	for _, c := range cases {
		if got := ticketCell(c.s); got != c.ticket {
			t.Errorf("ticketCell(%q) = %q, want %q", c.s.CustomTitle, got, c.ticket)
		}
		if got := titleCell(c.s); got != c.title {
			t.Errorf("titleCell(%q) = %q, want %q", c.s.CustomTitle, got, c.title)
		}
		if n := len([]rune(ticketCell(c.s))); n >= ticketColWidth {
			t.Errorf("ticket cell %q is %d wide, column is %d", ticketCell(c.s), n, ticketColWidth)
		}
	}
}

// onSession1111 leaves the cursor on the fixture session titled
// "ACME-118 ACME-121 nightly ETL retries".
func onSession1111(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	if s := app.Sessions().CursorSession(); s == nil || !strings.HasPrefix(s.ID, "1111") {
		t.Fatalf("cursor not on session 1111: %+v", s)
	}
	return app
}

func currentTitle(t *testing.T, app *App) string {
	t.Helper()
	got, err := titles.LastCustomTitle(app.Sessions().CursorSession().FilePath)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTicketCommand(t *testing.T) {
	app := onSession1111(t)

	exec1(t, app, "ticket")
	if !strings.Contains(app.View(), "tickets: ACME-118, ACME-121 (main: ACME-118)") {
		t.Errorf(":ticket alone must list them:\n%s", app.View())
	}

	// add: lower case is accepted, an existing key is not duplicated.
	res, _ := exec1(t, app, "ticket add ops-7 ACME-118").(ResultMsg)
	if res.Err != "" || !res.Reload || !strings.Contains(res.Info, "added OPS-7, ACME-118") {
		t.Fatalf("add: %+v", res)
	}
	if got := currentTitle(t, app); got != "ACME-118 ACME-121 OPS-7 nightly ETL retries" {
		t.Fatalf("after add: %q", got)
	}
	send(app, loadSessionsCmd(nil)())
	if view := app.View(); !strings.Contains(view, "ACME-118 +2") || !strings.Contains(view, "nightly ETL retries") {
		t.Errorf("list after add:\n%s", view)
	}

	// main: promote one that is already there.
	if res, _ := exec1(t, app, "ticket main OPS-7").(ResultMsg); !strings.Contains(res.Info, "OPS-7 is now the main ticket") {
		t.Fatalf("main: %+v", res)
	}
	if got := currentTitle(t, app); got != "OPS-7 ACME-118 ACME-121 nightly ETL retries" {
		t.Fatalf("after main: %q", got)
	}
	send(app, loadSessionsCmd(nil)())

	// rm: one present and one absent.
	res, _ = exec1(t, app, "ticket rm ACME-121 NOPE-1").(ResultMsg)
	if res.Err != "" || !strings.Contains(res.Info, "not present: NOPE-1") {
		t.Fatalf("rm: %+v", res)
	}
	if got := currentTitle(t, app); got != "OPS-7 ACME-118 nightly ETL retries" {
		t.Fatalf("after rm: %q", got)
	}
	send(app, loadSessionsCmd(nil)())
	if got := app.Sessions().CursorSession().Tickets; !reflect.DeepEqual(got, []string{"OPS-7", "ACME-118"}) {
		t.Errorf("tickets after reload = %v", got)
	}
}

func TestTicketCommandRefusals(t *testing.T) {
	app := onSession1111(t)
	before := currentTitle(t, app)
	cases := map[string]string{
		"ticket add":              ":ticket add KEY..",
		"ticket add not-a-key":    "is not an issue key",
		"ticket frobnicate OPS-1": ":ticket add KEY..",
		"ticket main OPS-1 OPS-2": "takes exactly one key",
		"ticket rm NOPE-1":        "not a ticket of this session: NOPE-1",
		"ticket add ACME-118":     "nothing to change",
		"ticket main ACME-118":    "nothing to change",
	}
	for line, want := range cases {
		if msg := exec1(t, app, line); msg != nil {
			t.Errorf("%q returned a command; it must be refused up front", line)
		}
		if !strings.Contains(app.View(), want) {
			t.Errorf("%q: message %q not shown", line, want)
		}
	}
	if got := currentTitle(t, app); got != before {
		t.Errorf("a refused command changed the title: %q", got)
	}

	list := newTestApp(t)
	if exec1(t, list, "ticket add OPS-1"); !strings.Contains(list.View(), "needs a session under the cursor") {
		t.Error("project list: must ask for a session")
	}
}

// Adding a ticket to a session that only has a generated title keeps that
// title as the summary.
func TestTicketAddOnSessionWithoutOwnTitle(t *testing.T) {
	app := newTestApp(t)
	selectSessionPrefix(t, app, "2222") // "Rotate TLS certificates", generated
	s := app.Sessions().CursorSession()
	if s.CustomTitle != "" {
		t.Fatalf("fixture changed: %q", s.CustomTitle)
	}
	if res, _ := exec1(t, app, "ticket add OPS-3").(ResultMsg); res.Err != "" {
		t.Fatalf("add: %+v", res)
	}
	if got := currentTitle(t, app); got != "OPS-3 Rotate TLS certificates" {
		t.Errorf("title = %q", got)
	}
}

func TestParseHandoffArgs(t *testing.T) {
	cases := []struct {
		in      string
		tickets []string
		focus   string
		chosen  bool
	}{
		{"write the tests", nil, "write the tests", false},
		{"ACME-121 :: write the tests", []string{"ACME-121"}, "write the tests", true},
		{"acme-121 OPS-7::write the tests", []string{"ACME-121", "OPS-7"}, "write the tests", true},
		{":: write the tests", nil, "write the tests", true},
		// Not a ticket list on the left: the "::" belongs to the focus.
		{"explain std::move in the parser", nil, "explain std::move in the parser", false},
		{"ACME-121 and more :: x", nil, "ACME-121 and more :: x", false},
		{"ACME-121 ::", []string{"ACME-121"}, "", true},
		{"", nil, "", false},
	}
	for _, c := range cases {
		tk, focus, chosen := parseHandoffArgs(c.in)
		if !reflect.DeepEqual(tk, c.tickets) || focus != c.focus || chosen != c.chosen {
			t.Errorf("parseHandoffArgs(%q) = %v, %q, %v; want %v, %q, %v", c.in, tk, focus, chosen, c.tickets, c.focus, c.chosen)
		}
	}
}

func TestHandoffWithChosenTickets(t *testing.T) {
	_, spawned, _ := stubHandoff(t, "Title: retry tests\n\nbody", nil)
	app := onSession1111(t)

	if res, _ := exec1(t, app, "handoff ACME-121 :: write the tests").(ResultMsg); res.Err != "" {
		t.Fatalf("handoff: %+v", res)
	}
	if spawned.Name != "ACME-121 retry tests" {
		t.Errorf("chosen ticket: new session named %q", spawned.Name)
	}
	if res, _ := exec1(t, app, "handoff :: write the tests").(ResultMsg); res.Err != "" {
		t.Fatalf("handoff: %+v", res)
	}
	if spawned.Name != "retry tests" {
		t.Errorf("no tickets: new session named %q", spawned.Name)
	}
	if res, _ := exec1(t, app, "handoff write the tests").(ResultMsg); res.Err != "" {
		t.Fatalf("handoff: %+v", res)
	}
	if spawned.Name != "ACME-118 ACME-121 retry tests" {
		t.Errorf("default: new session named %q, want every ticket of the source", spawned.Name)
	}
	if exec1(t, app, "handoff ACME-121 ::"); !strings.Contains(app.View(), ":handoff [KEY.. ::]") {
		t.Error("tickets without a focus must show the usage")
	}
}
