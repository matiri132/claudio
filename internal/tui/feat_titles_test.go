package tui

import (
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/titles"
)

func TestCustomTitleAndTicketsFromFixture(t *testing.T) {
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	list := app.View()
	// Tickets have their own column; the title column shows the summary.
	if !strings.Contains(list, "ACME-118 +1") || !strings.Contains(list, "nightly ETL retries") {
		t.Errorf("session list does not show the /rename title and its tickets:\n%s", list)
	}
	if strings.Contains(list, "Add retries to nightly ETL") {
		t.Error("generated title still shown for a session that has its own")
	}
	press(app, "d")
	card := app.View()
	if !strings.Contains(card, "Tickets:") || !strings.Contains(card, "ACME-118, ACME-121") {
		t.Errorf("describe card does not list the tickets:\n%s", card)
	}
}

func TestTitleCommand(t *testing.T) {
	app := newTestApp(t)

	typeCommand(app, "title OPS-9 from the project list")
	if !strings.Contains(app.View(), "needs a session under the cursor") {
		t.Error(":title outside a session list must explain itself")
	}

	selectSessionPrefix(t, app, "2222")
	typeCommand(app, "title")
	if !strings.Contains(app.View(), ":title <text>") {
		t.Error(":title without text must show its usage")
	}

	s := app.Sessions().CursorSession()
	if s == nil {
		t.Fatal("no cursor session")
	}
	id, path := s.ID, s.FilePath

	// typeCommand discards the returned command; run it by hand.
	app.commandMode = false
	cmd := app.execCommand("title OPS-9   rotate   certs")
	if cmd == nil {
		t.Fatal(":title returned no command")
	}
	msg := cmd()
	res, ok := msg.(ResultMsg)
	if !ok || res.Err != "" || !res.Reload {
		t.Fatalf("result = %#v", msg)
	}
	if got, _ := titles.LastCustomTitle(path); got != "OPS-9 rotate certs" {
		t.Fatalf("transcript title = %q", got)
	}

	send(app, loadSessionsCmd(nil)())
	view := app.View()
	if !strings.Contains(view, "OPS-9") || !strings.Contains(view, "rotate certs") {
		t.Errorf("new title not shown after reload:\n%s", view)
	}
	_ = id
}
