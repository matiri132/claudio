package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/domain"
)

// fakeOverlay is the smallest Overlay: it shows a counter, increments it on
// "x", closes on esc and can pretend to hold a text input.
type fakeOverlay struct {
	hits      int
	capturing bool
	inited    bool
}

type fakeOverlayLoaded struct{}

func (o *fakeOverlay) Title() string { return ":fake  ▸  demo" }
func (o *fakeOverlay) Init() tea.Cmd { return func() tea.Msg { return fakeOverlayLoaded{} } }
func (o *fakeOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	switch m := msg.(type) {
	case fakeOverlayLoaded:
		o.inited = true
	case tea.KeyMsg:
		switch m.String() {
		case "esc":
			return nil, nil
		case "x":
			o.hits++
		}
	}
	return o, nil
}
func (o *fakeOverlay) View(w, h int) string {
	return strings.Repeat("overlay body\n", 2) + "hits=" + string(rune('0'+o.hits))
}
func (o *fakeOverlay) HelpLine() string    { return "[x] hit • [esc] back" }
func (o *fakeOverlay) CapturingText() bool { return o.capturing }

func TestOverlayLifecycle(t *testing.T) {
	app := newTestApp(t)
	o := &fakeOverlay{}
	cmd := app.OpenOverlay(o)
	if cmd == nil {
		t.Fatal("OpenOverlay must return the overlay's Init command")
	}
	send(app, cmd()) // non-key messages reach the overlay
	if !o.inited {
		t.Fatal("Init message did not reach the overlay")
	}

	press(app, "x", "x")
	if o.hits != 2 {
		t.Fatalf("keys not routed to the overlay: hits=%d", o.hits)
	}
	// Keys must not leak to the list underneath: "d" would open describe.
	press(app, "d")
	if app.sessions.mode != modeGroups {
		t.Fatalf("key leaked to the session list: mode=%d", app.sessions.mode)
	}
	snapshot(t, app, "overlay_open")

	press(app, "esc")
	if app.Overlay() != nil {
		t.Fatal("esc did not close the overlay")
	}
	snapshot(t, app, "overlay_closed") // identical to the plain groups view
}

func TestOverlayCommandMode(t *testing.T) {
	app := newTestApp(t)
	o := &fakeOverlay{}
	app.OpenOverlay(o)

	press(app, ":")
	if !app.commandMode {
		t.Fatal(": must open command mode over an overlay")
	}
	press(app, "esc")

	o.capturing = true
	press(app, ":")
	if app.commandMode {
		t.Fatal(": must go to the overlay while it captures text")
	}
}

func TestRegisteredCommandRuns(t *testing.T) {
	app := newTestApp(t)
	typeCommand(app, "help")
	if app.sessions.mode != modeHelp {
		t.Fatalf(":help did not open the help card: mode=%d", app.sessions.mode)
	}
	typeCommand(app, "help")
	if app.sessions.mode != modeGroups {
		t.Fatalf(":help did not toggle back: mode=%d", app.sessions.mode)
	}
}

func TestRegisterCommandRejectsClashes(t *testing.T) {
	saved := commandRegistry
	t.Cleanup(func() { commandRegistry = saved })
	run := func(*App, string) tea.Cmd { return nil }

	mustPanic := func(name string, c Command) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected a panic", name)
			}
		}()
		RegisterCommand(c)
	}
	mustPanic("builtin verb", Command{Names: []string{"trash"}, Run: run})
	mustPanic("duplicate verb", Command{Names: []string{"help"}, Run: run})
	mustPanic("reserved key", Command{Names: []string{"zzz"}, Key: "d", Run: run})
	mustPanic("no run", Command{Names: []string{"zzz"}})

	RegisterCommand(Command{Names: []string{"zzz", "zz"}, Key: "z", Help: "test", Run: run})
	mustPanic("duplicate key", Command{Names: []string{"yyy"}, Key: "z", Run: run})
	if lookupCommand("zz") == nil || lookupKey("z") == nil {
		t.Error("alias or key not registered")
	}
}

func TestCommandKeyOnlyInListModes(t *testing.T) {
	saved := commandRegistry
	t.Cleanup(func() { commandRegistry = saved })
	var got []string
	RegisterCommand(Command{Names: []string{"zzz"}, Key: "z", Help: "test command", KeyHelp: "test key",
		Run: func(_ *App, rest string) tea.Cmd { got = append(got, "ran:"+rest); return nil }})

	app := newTestApp(t)
	press(app, "z")
	typeCommand(app, "zzz  some   text ")
	if len(got) != 2 || got[0] != "ran:" || got[1] != "ran:some   text" {
		t.Fatalf("runs = %q", got)
	}
	press(app, "?") // help card: the key must not fire here
	press(app, "z")
	if len(got) != 2 {
		t.Fatalf("command key fired outside a list mode: %q", got)
	}
	view := app.View()
	if !strings.Contains(view, ":zzz") || !strings.Contains(view, "test command") || !strings.Contains(view, "test key") {
		t.Error("registered command missing from the help card")
	}
}

func TestEnricherMarkerAndCardLines(t *testing.T) {
	savedE, savedC, savedM := sessionEnrichers, sessionCardLines, sessionMarker
	t.Cleanup(func() { sessionEnrichers, sessionCardLines, sessionMarker = savedE, savedC, savedM })

	RegisterSessionEnricher(func(ss []domain.SessionSummary) {
		for i := range ss {
			if strings.HasPrefix(ss[i].ID, "1111") {
				ss[i].CustomTitle = "ACME-118 custom title"
				ss[i].Status = domain.StatusWaiting
			}
		}
	})
	RegisterSessionCardLines(func(s domain.SessionSummary) []CardLine {
		return []CardLine{{Label: "Extra:", Value: "status=" + s.Status}}
	})
	sessionMarker = func(s domain.SessionSummary) string {
		if s.Status == domain.StatusWaiting {
			return "?"
		}
		return idleGlyph
	}

	app := newTestApp(t)
	press(app, "j", "enter")
	list := app.View()
	if !strings.Contains(list, "ACME-118") || !strings.Contains(list, "custom title") {
		t.Error("custom title not shown in the session list")
	}
	if !strings.Contains(list, "│ ?  ") {
		t.Error("custom marker not shown in the session list")
	}
	press(app, "j", "d")
	card := app.View()
	if !strings.Contains(card, "Extra:") || !strings.Contains(card, "status=waiting") {
		t.Error("registered card line missing from the describe card")
	}
	if !strings.Contains(card, "ACME-118 custom title") {
		t.Error("describe card does not show the custom title")
	}
}
