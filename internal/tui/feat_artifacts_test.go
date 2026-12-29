package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// openArtifactsOn opens :artifacts on the fixture session 1111 (three
// files: README.md, etl/nightly.py, etl/retry.py) and feeds it its data.
func openArtifactsOn(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111") // acme-api, second session = 1111
	if s := app.Sessions().CursorSession(); s == nil || !strings.HasPrefix(s.ID, "1111") {
		t.Fatalf("cursor not on session 1111: %+v", s)
	}
	app.commandMode = false
	cmd := app.execCommand("artifacts")
	if cmd == nil || app.Overlay() == nil {
		t.Fatal(":artifacts did not open an overlay")
	}
	send(app, cmd())
	return app
}

func TestArtifactsOverlay(t *testing.T) {
	app := openArtifactsOn(t)
	snapshot(t, app, "artifacts")

	view := app.View()
	for _, want := range []string{"3 of 3 files", "README.md", "etl/nightly.py", "etl/retry.py", "MultiEdit", "✗"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q", want)
		}
	}
	if strings.Contains(view, "forbidden.conf") {
		t.Error("a write that failed is listed as an artifact")
	}

	press(app, "f")
	view = app.View()
	if !strings.Contains(view, "1 of 3 files") || strings.Contains(view, "retry.py") {
		t.Errorf("documents filter:\n%s", view)
	}
	press(app, "f", "esc")
	if app.Overlay() != nil {
		t.Fatal("esc did not close :artifacts")
	}
}

func TestArtifactsOpenAndEdit(t *testing.T) {
	savedOpen, savedEdit := openArtifact, editorCommand
	t.Cleanup(func() { openArtifact, editorCommand = savedOpen, savedEdit })
	var opened, edited string
	openArtifact = func(p string) error { opened = p; return nil }
	editorCommand = func(p string) (tea.Cmd, error) { edited = p; return nil, nil }

	app := openArtifactsOn(t)
	o := app.Overlay().(*artifactsOverlay)

	press(app, "j") // second row: etl/nightly.py
	_, cmd := o.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter returned no command")
	}
	msg := cmd()
	if opened != "/home/u/acme-api/etl/nightly.py" {
		t.Errorf("opened %q", opened)
	}
	if r, ok := msg.(ResultMsg); !ok || !strings.Contains(r.Info, "nightly.py") {
		t.Errorf("result = %#v", msg)
	}

	// The fixture paths do not exist: e must say so instead of starting an
	// editor on a missing file.
	_, cmd = o.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	if r, ok := cmd().(ResultMsg); !ok || !strings.Contains(r.Warn, "no longer exists") || edited != "" {
		t.Errorf("e on a missing file: %#v, edited=%q", cmd(), edited)
	}

	// With a file that exists, e hands its path to the editor.
	real := filepath.Join(t.TempDir(), "notes.md")
	_ = os.WriteFile(real, []byte("x"), 0o644)
	o.all[o.cursor].Path = real
	o.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	if edited != real {
		t.Errorf("editor got %q, want %q", edited, real)
	}
}

func TestArtifactsKeyAndGuard(t *testing.T) {
	app := newTestApp(t)
	press(app, "a") // project list: no session under the cursor
	if app.Overlay() != nil || !strings.Contains(app.View(), "needs a session under the cursor") {
		t.Error("a in the project list must warn, not open")
	}
	selectSessionPrefix(t, app, "2222")
	press(app, "a")
	if app.Overlay() == nil {
		t.Error("a in the session list must open :artifacts")
	}
}

func TestArtifactsEmptySession(t *testing.T) {
	app := newTestApp(t)
	selectSessionPrefix(t, app, "2222") // no files
	app.commandMode = false
	send(app, app.execCommand("art")())
	if !strings.Contains(app.View(), "has not written or edited any file") {
		t.Errorf("empty state missing:\n%s", app.View())
	}
}
