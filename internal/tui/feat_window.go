package tui

import (
	"errors"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/windowfocus"
)

// Window labels and focus. Every session claudio opens gets a window title
// made of the project, the session title and a marker; Enter on a session
// that is already running focuses the window that carries its marker
// instead of refusing.

// focusEnv is the desktop Focus talks to. Replaced in tests.
var focusEnv = windowfocus.SystemEnv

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
	return windowfocus.Label(v.projectLabel(s), displayTitle(s), s.ID)
}

// newWindowTitle is the label for a session that does not exist yet.
func newWindowTitle(cfg config.Config, cwd, title, sessionID string) string {
	if !cfg.Terminal.LabelsWindows() {
		return ""
	}
	return windowfocus.Label(filepath.Base(cwd), title, sessionID)
}

// focusSessionCmd brings the window of a running session to the front.
func focusSessionCmd(s domain.SessionSummary) tea.Cmd {
	id, title := s.ID, displayTitle(s)
	return func() tea.Msg {
		_, err := windowfocus.Focus(focusEnv(), id)
		switch {
		case err == nil:
			return ResultMsg{Info: "focused the window of " + truncate(title, 50)}
		case errors.Is(err, windowfocus.ErrNotFound):
			return ResultMsg{Warn: "session is running, but no window is labelled for it — it was not opened from claudio, or its title was changed"}
		case errors.Is(err, windowfocus.ErrUnsupported):
			return ResultMsg{Warn: "session is running; cannot focus its window on this desktop (needs i3-msg, swaymsg, hyprctl or xdotool)"}
		}
		return ResultMsg{Warn: "session is running; " + err.Error()}
	}
}
