package tui

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/testkit"
)

// newTestApp builds the TUI over the transcript fixtures with a fake home,
// a pinned clock, a fixed 160x45 terminal and colors disabled, then feeds
// it the loaded sessions synchronously. What View() returns is therefore
// reproducible and can be compared against golden files.
func newTestApp(t *testing.T) *App {
	t.Helper()
	// The fixtures are copied into the fake home so every path on screen
	// renders as "~/.claude/projects/..." whatever the checkout location.
	testkit.HomeWithFixtures(t)

	prevNow := timeNow
	timeNow = func() time.Time { return time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC) }
	prevProfile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() {
		timeNow = prevNow
		lipgloss.SetColorProfile(prevProfile)
	})

	meta, err := metadata.Load()
	if err != nil {
		t.Fatalf("metadata.Load: %v", err)
	}
	app := New(config.Default(), meta)
	send(app, tea.WindowSizeMsg{Width: 160, Height: 45})
	send(app, loadSessionsCmd(meta.MemberOwners())())
	return app
}

func send(app *App, msg tea.Msg) { app.Update(msg) }

// press feeds one key per argument: "enter", "esc", "tab", "up", "down",
// "backspace", or a single printable character.
func press(app *App, keys ...string) {
	special := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab,
		"up": tea.KeyUp, "down": tea.KeyDown, "backspace": tea.KeyBackspace,
		"space": tea.KeySpace,
	}
	for _, k := range keys {
		if k == "space" {
			// As bubbletea reads it from a terminal: the type and the rune.
			send(app, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
			continue
		}
		if kt, ok := special[k]; ok {
			send(app, tea.KeyMsg{Type: kt})
			continue
		}
		send(app, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
}

// typeCommand enters command mode, types line and submits it.
func typeCommand(app *App, line string) {
	press(app, ":")
	for _, r := range line {
		if r == ' ' {
			press(app, "space")
			continue
		}
		press(app, string(r))
	}
	press(app, "enter")
}

func snapshot(t *testing.T, app *App, name string) {
	t.Helper()
	testkit.Golden(t, name+".golden.txt", []byte(app.View()+"\n"))
}

// The screens every later change must not alter by accident. Tests that
// act on a row press "j" first to land on the second one, acme-api, which
// has two sessions.
func TestSnapshots(t *testing.T) {
	t.Run("groups", func(t *testing.T) {
		app := newTestApp(t)
		snapshot(t, app, "groups")
	})
	t.Run("describe_group", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "j", "d")
		snapshot(t, app, "describe_group")
	})
	t.Run("detail", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "j", "enter")
		snapshot(t, app, "detail")
	})
	t.Run("describe_session", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "j", "enter", "j", "d")
		snapshot(t, app, "describe_session")
	})
	// Enter must work on a fresh start, without moving the cursor first.
	t.Run("enter_on_start", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "enter")
		if app.sessions.mode != modeDetail {
			t.Fatalf("Enter on start: mode = %d, want modeDetail", app.sessions.mode)
		}
		snapshot(t, app, "enter_on_start")
	})
	t.Run("help", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "?")
		snapshot(t, app, "help")
	})
	t.Run("command_prompt", func(t *testing.T) {
		app := newTestApp(t)
		press(app, ":", "g", "r")
		snapshot(t, app, "command_prompt")
	})
	t.Run("unknown_command", func(t *testing.T) {
		app := newTestApp(t)
		typeCommand(app, "nope")
		snapshot(t, app, "unknown_command")
	})
	t.Run("trash_empty", func(t *testing.T) {
		app := newTestApp(t)
		typeCommand(app, "trash")
		send(app, loadTrashCmd()())
		snapshot(t, app, "trash_empty")
	})
}
