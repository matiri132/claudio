package tui

import tea "github.com/charmbracelet/bubbletea"

// Overlay is a full-body view opened on top of the session list by a
// command: a file list, a conversation reader, an editor of saved
// commands. It keeps the banner, breadcrumb, toast and status bar of the
// main view and replaces only the body and the footer help line.
//
// A feature implements Overlay in its own file and opens it with
// App.OpenOverlay, so adding a view never touches the mode switch of
// SessionsView.
type Overlay interface {
	// Title is the breadcrumb shown after "claudio  ▸  ".
	Title() string
	// Init returns the command that loads the overlay's data, or nil.
	Init() tea.Cmd
	// Update handles a message. Returning a nil Overlay closes it.
	Update(msg tea.Msg) (Overlay, tea.Cmd)
	// View renders the body in at most width x height cells.
	View(width, height int) string
	// HelpLine is the footer hint, e.g. "[↵] open • [esc] back".
	HelpLine() string
}

// TextCapturer is implemented by overlays that have a text input. While
// CapturingText returns true every key goes to the overlay, including ":"
// which otherwise opens command mode.
type TextCapturer interface {
	CapturingText() bool
}

// OpenOverlay shows o and returns its Init command.
func (a *App) OpenOverlay(o Overlay) tea.Cmd {
	a.overlay = o
	if o == nil {
		return nil
	}
	return o.Init()
}

// Overlay returns the overlay on screen, or nil.
func (a *App) Overlay() Overlay { return a.overlay }

func (a *App) overlayCapturesText() bool {
	tc, ok := a.overlay.(TextCapturer)
	return ok && tc.CapturingText()
}

// updateOverlay routes a message while an overlay is open. Keys go to the
// overlay only; everything else (ticks, loads, resizes) goes to both, so
// the list underneath keeps refreshing.
func (a *App) updateOverlay(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch {
		case k.String() == "ctrl+c":
			return a, tea.Quit
		case k.String() == ":" && !a.overlayCapturesText():
			a.commandMode = true
			a.commandBuf = ""
			return a, nil
		}
		next, cmd := a.overlay.Update(msg)
		a.overlay = next
		return a, cmd
	}
	var cmds []tea.Cmd
	var cmd tea.Cmd
	a.sessions, cmd = a.sessions.Update(msg)
	cmds = append(cmds, cmd)
	if a.overlay != nil {
		a.overlay, cmd = a.overlay.Update(msg)
		cmds = append(cmds, cmd)
	}
	return a, tea.Batch(cmds...)
}
