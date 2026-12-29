package tui

import (
	"errors"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/wm"
)

// Window labels and focus. Every session claudio opens gets a window title
// made of the project, the session title and a marker; Enter on a session
// that is already running focuses the window that carries its marker
// instead of refusing.

// focusEnv is the desktop the window manager is detected from. Replaced in
// tests.
var focusEnv = wm.SystemEnv

// projectLabel is the name shown for the project a session belongs to: the
// user's rename when there is one, else the directory name.
func (v *SessionsView) projectLabel(s domain.SessionSummary) string {
	for _, g := range v.groups {
		for _, gs := range g.Sessions {
			if gs.ID == s.ID {
				name := pathutil.FriendlyName(g.Path)
				if v.meta != nil {
					name = v.meta.DisplayName(g.Path, name)
				}
				return name
			}
		}
	}
	return pathutil.FriendlyName(s.DisplayPath())
}

// windowTitle is the label for the window of an existing session, or ""
// when the user turned labels off.
func (v *SessionsView) windowTitle(s domain.SessionSummary) string {
	if !v.cfg.Terminal.LabelsWindows() {
		return ""
	}
	return wm.Label(v.projectLabel(s), displayTitle(s), s.ID)
}

// newWindowTitle is the label for a session that does not exist yet.
func newWindowTitle(cfg config.Config, cwd, title, sessionID string) string {
	if !cfg.Terminal.LabelsWindows() {
		return ""
	}
	return wm.Label(filepath.Base(cwd), title, sessionID)
}

// focusSessionCmd brings the window of a running session to the front.
func focusSessionCmd(s domain.SessionSummary) tea.Cmd {
	id, title := s.ID, displayTitle(s)
	return func() tea.Msg {
		err := wm.Detect(focusEnv()).Focus(wm.ForSession(id))
		switch {
		case err == nil:
			return ResultMsg{Info: "focused the window of " + truncate(title, 50)}
		case errors.Is(err, wm.ErrNotFound):
			return ResultMsg{Warn: "session is running, but no window is labelled for it — it was not opened from claudio, or its title was changed"}
		case errors.Is(err, wm.ErrUnsupported):
			return ResultMsg{Warn: "session is running; cannot focus its window on this desktop (needs i3, sway, Hyprland, or X11 with xdotool)"}
		}
		return ResultMsg{Warn: "session is running; " + err.Error()}
	}
}

// readFocus reads the focused window on every refresh. Tests turn it off
// so a recorded desktop sees only the commands they test.
var readFocus = focusedWindow

// focusedWindow is the window that has the focus, zero when the window
// manager cannot tell. A session the user looks at loses its unseen mark.
func focusedWindow() wm.WindowID {
	fr, ok := wm.Detect(focusEnv()).(wm.FocusReporter)
	if !ok {
		return wm.WindowID{}
	}
	w, err := fr.Focused()
	if err != nil {
		return wm.WindowID{}
	}
	return w
}
