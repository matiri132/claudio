package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/notify"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Desktop notifications when a session starts waiting for the user or
// finishes its turn. They only fire while claudio is open: claudio is what
// watches the status files.

type notifyFailedMsg struct{ err error }

var (
	notifyTracker = notify.NewTracker()
	// notifyWarned keeps the "notifier missing" warning to one per run.
	notifyWarned bool
)

func notifyStates(groups []domain.Group) []notify.SessionState {
	meta, _ := metadata.Load()
	var out []notify.SessionState
	for _, g := range groups {
		project := pathutil.FriendlyName(g.Path)
		if meta != nil {
			project = meta.DisplayName(g.Path, project)
		}
		for _, s := range g.Sessions {
			out = append(out, notify.SessionState{ID: s.ID, Status: s.Status, Title: displayTitle(s), Project: project})
		}
	}
	return out
}

func init() {
	RegisterLoadedObserver(func(cfg config.Config, groups []domain.Group) tea.Cmd {
		// Observe even when disabled so that turning notifications on
		// later does not replay everything that happened meanwhile.
		events := notifyTracker.Observe(notifyStates(groups))
		if !cfg.Notify.On() || len(events) == 0 {
			return nil
		}
		sender := notify.Sender{Command: cfg.Notify.Command}
		return func() tea.Msg {
			for _, e := range events {
				if err := sender.Send(e); err != nil {
					return notifyFailedMsg{err: err}
				}
			}
			return nil
		}
	})
}
