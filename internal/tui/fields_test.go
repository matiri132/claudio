package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The command line takes a paste with accents and colons, and a long line
// keeps its end, where the cursor is, on screen.
func TestCommandLineTakesPasteAndScrolls(t *testing.T) {
	saved := commandRegistry
	t.Cleanup(func() { commandRegistry = saved })
	var got []string
	RegisterCommand(Command{Names: []string{"zzz"}, Help: "test command",
		Run: func(_ *App, rest string) tea.Cmd { got = append(got, rest); return nil }})

	app := newTestApp(t)
	press(app, ":")
	long := "zzz " + strings.Repeat("descripción larga: ", 12) + "fin-ñ"
	paste(app, long)
	lines := strings.Split(app.View(), "\n")
	if footer := lines[len(lines)-1]; !strings.Contains(footer, "fin-ñ") {
		t.Errorf("the end of the command is not on screen: %q", footer)
	}
	press(app, "enter")
	if want := strings.TrimPrefix(long, "zzz "); len(got) != 1 || got[0] != want {
		t.Fatalf("runs = %q, want [%q]", got, want)
	}
}

// Tab completion still replaces the line and leaves the cursor at its end.
func TestCommandCompletionKeepsTyping(t *testing.T) {
	app := newTestApp(t)
	press(app, ":")
	paste(app, "consolidate")
	press(app, "tab")
	line := app.command.Value()
	if !strings.HasPrefix(line, "consolidate ") || line == "consolidate " {
		t.Fatalf("no completion: %q", line)
	}
	press(app, "x")
	if got := app.command.Value(); got != line+"x" {
		t.Errorf("typed after completion: %q, want %q", got, line+"x")
	}
}

// The new-folder field of the :move browser takes a paste with ñ and a
// colon, which does not open the command line.
func TestMoveNewFolderTakesPaste(t *testing.T) {
	app := newTestApp(t)
	dir := t.TempDir()
	app.sessions.mode = modeMove
	app.sessions.moveBrowserDir = dir
	press(app, "c")
	if !app.sessions.moveCreateMode {
		t.Fatal("c did not start a new folder")
	}
	paste(app, "carpeta: ñandú")
	if app.commandMode {
		t.Fatal("':' in the folder name opened the command line")
	}
	press(app, "enter")
	if _, err := os.Stat(filepath.Join(dir, "carpeta: ñandú")); err != nil {
		t.Errorf("folder not created: %v", err)
	}
}

// The transcript search takes a paste and cursor movement.
func TestViewSearchEditsInTheMiddle(t *testing.T) {
	app := openViewOn(t)
	o := app.Overlay().(*viewOverlay)
	press(app, "/")
	paste(app, "REXADME")
	for i := 0; i < 4; i++ {
		send(app, tea.KeyMsg{Type: tea.KeyLeft})
	}
	press(app, "backspace", "enter")
	_ = app.View() // the overlay lays its lines out, and searches them, when drawn
	if o.query != "README" || len(o.matches) != 1 {
		t.Errorf("query = %q, matches = %v; want README with one match", o.query, o.matches)
	}
}
