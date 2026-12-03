package wm

import (
	"fmt"
	"regexp"
	"strings"
)

// hyprlandManager focuses by title. Hyprland has no WM_WINDOW_ROLE.
type hyprlandManager struct{ env Env }

func (*hyprlandManager) Name() string { return "Hyprland" }

func (m *hyprlandManager) Focus(w WindowID) error {
	if w.Marker == "" {
		return ErrNotFound
	}
	out, err := m.env.Run("hyprctl", "dispatch", "focuswindow", "title:"+regexp.QuoteMeta(w.Marker))
	if err != nil || !strings.Contains(out, "ok") {
		return ErrNotFound
	}
	return nil
}

// x11Manager covers any other X11 window manager through xdotool: focus
// only, by title.
type x11Manager struct{ env Env }

func (*x11Manager) Name() string { return "X11 (xdotool)" }

func (m *x11Manager) Focus(w WindowID) error {
	if w.Marker == "" {
		return ErrNotFound
	}
	out, err := m.env.Run("xdotool", "search", "--name", regexp.QuoteMeta(w.Marker))
	ids := strings.Fields(out)
	if err != nil || len(ids) == 0 {
		return ErrNotFound
	}
	// The last id is the most recently mapped window with that title.
	if _, err := m.env.Run("xdotool", "windowactivate", ids[len(ids)-1]); err != nil {
		return fmt.Errorf("xdotool could not activate the window: %w", err)
	}
	return nil
}
