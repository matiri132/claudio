package tui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/launch"
)

// captureSpawn records the options of the next new session instead of
// opening a terminal.
func captureSpawn(t *testing.T) *[]launch.Options {
	t.Helper()
	var got []launch.Options
	saved := newSpawn
	newSpawn = func(_ config.Config, o launch.Options) error {
		got = append(got, o)
		return nil
	}
	t.Cleanup(func() { newSpawn = saved })
	return &got
}

func paste(app *App, s string) {
	send(app, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
}

// launchCmd runs a command the way the program would, feeding its message
// back, so a launch reaches newSpawn.
func launchCmd(app *App, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if msg := cmd(); msg != nil {
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				launchCmd(app, c)
			}
			return
		}
		send(app, msg)
	}
}

// openTaskStep puts the cursor on a session and starts :new, which goes
// straight to the task of a new session in its project.
func openTaskStep(t *testing.T) *App {
	t.Helper()
	app := newTestApp(t)
	selectSessionPrefix(t, app, "3333")
	press(app, ":", "n", "e", "w", "enter")
	if !app.sessions.newAskingTask {
		t.Fatalf("not on the task step:\n%s", app.View())
	}
	return app
}

// onDisk points the new session at a real folder: the fixture projects are
// not on disk, and a launch needs one.
func onDisk(t *testing.T, app *App) {
	t.Helper()
	app.sessions.newTargetProject = &domain.Group{Path: t.TempDir()}
}

const longTask = "Revisar el pipeline de despliegue: la etapa de migración falla " +
	"cuando la base tiene más de una réplica, y el reintento no espera a que " +
	"el líder cambie. Hay que reproducirlo, proponer un arreglo y dejar una " +
	"prueba que cubra el caso del cambio de líder durante la migración final."

// A pasted task with accents, ñ and colons arrives whole, and every word
// of it is on screen even when it is longer than a line.
func TestNewTaskTakesPasteAccentsAndColons(t *testing.T) {
	app := openTaskStep(t)
	paste(app, longTask)
	press(app, " ", "ñ", ":", "ú")
	if app.commandMode {
		t.Fatal("':' in the task opened the command line")
	}
	want := longTask + " ñ:ú"
	if got := app.sessions.newText.Value(); got != want {
		t.Fatalf("task = %q, want %q", got, want)
	}
	view := app.View()
	for _, w := range []string{"Revisar", "réplica,", "migración", "final.", "ñ:ú"} {
		if !strings.Contains(view, w) {
			t.Errorf("%q is not on screen:\n%s", w, view)
		}
	}
}

// Enter launches with the typed task; a short one-line task goes on the
// command line.
func TestNewTaskLaunchesInline(t *testing.T) {
	got := captureSpawn(t)
	app := openTaskStep(t)
	onDisk(t, app)
	paste(app, "Arreglar el login: sesión expirada")
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	launchCmd(app, cmd)
	if len(*got) != 1 {
		t.Fatalf("%d launches, want 1", len(*got))
	}
	if o := (*got)[0]; o.InitialPrompt != "Arreglar el login: sesión expirada" || o.PromptFile != "" {
		t.Errorf("prompt = %q, file = %q", o.InitialPrompt, o.PromptFile)
	}
}

// A task with line breaks, pasted or typed with alt+enter, travels in a
// file, kept whole.
func TestNewMultiLineTaskGoesThroughAFile(t *testing.T) {
	got := captureSpawn(t)
	app := openTaskStep(t)
	onDisk(t, app)
	paste(app, "primera línea\nsegunda línea")
	send(app, tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	press(app, "t", "e", "r", "c", "e", "r", "a")
	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	launchCmd(app, cmd)
	if len(*got) != 1 {
		t.Fatalf("%d launches, want 1", len(*got))
	}
	o := (*got)[0]
	if o.InitialPrompt != "" || o.PromptFile == "" {
		t.Fatalf("prompt = %q, file = %q; want the file", o.InitialPrompt, o.PromptFile)
	}
	data, err := os.ReadFile(o.PromptFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := "primera línea\nsegunda línea\ntercera"; string(data) != want {
		t.Errorf("file holds %q, want %q", data, want)
	}
}

// Backspace on an empty task still steps back instead of leaving.
func TestNewTaskBackspaceOnEmptyStepsBack(t *testing.T) {
	app := openTaskStep(t)
	press(app, "a", "backspace", "backspace")
	if !app.sessions.newAskingType || app.sessions.mode != modeNew {
		t.Errorf("backspace on an empty task did not go back to the session/project choice")
	}
}

// A long project name keeps its end, where the cursor is, on screen, and
// the footer fits the screen.
func TestNewNameScrollsToTheCursor(t *testing.T) {
	app := newTestApp(t)
	press(app, ":", "n", "e", "w", "enter", "p")
	name := strings.Repeat("proyecto-largo-", 12) + "fin-ñ"
	paste(app, name)
	if got := app.sessions.newName.Value(); got != name {
		t.Fatalf("name = %q, want %q", got, name)
	}
	lines := strings.Split(app.View(), "\n")
	footer := lines[len(lines)-1]
	if !strings.Contains(footer, "fin-ñ") {
		t.Errorf("the end of the name is not on screen: %q", footer)
	}
	if strings.Contains(footer, "proyecto-largo-proyecto-largo-proyecto-largo-proyecto-largo-proyecto-largo-proyecto-largo-proyecto-largo-") {
		t.Errorf("the footer shows the whole name instead of scrolling: %q", footer)
	}
}

// The project description takes the same free text, in the card.
func TestNewDescriptionIsFreeText(t *testing.T) {
	app := newTestApp(t)
	press(app, ":", "n", "e", "w", "enter", "p")
	paste(app, "nuevo-servicio")
	press(app, "enter", "y")
	if !app.sessions.newAskingDescription {
		t.Fatalf("not on the description step:\n%s", app.View())
	}
	paste(app, "API de facturación: emite y anula comprobantes")
	if got := app.sessions.newText.Value(); got != "API de facturación: emite y anula comprobantes" {
		t.Errorf("description = %q", got)
	}
	if view := app.View(); !strings.Contains(view, "facturación:") {
		t.Errorf("the description is not on screen:\n%s", view)
	}
}
