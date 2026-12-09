package tui

import (
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/sessionlabel"
	"github.com/matiri132/claudio/internal/wm"
)

// Client headers: every running session gets a label (client, colour,
// tickets, summary) for its window header and its status line badge.
// claudio run applies it when the session opens; this keeps it current
// when the title, the tickets or the client colour change, and gives a
// badge to sessions claudio did not open.

var (
	labelsMu sync.Mutex
	// labelsApplied remembers the label last applied per session, so an
	// unchanged session costs nothing on a refresh.
	labelsApplied = map[string]string{}
)

var (
	clientsMu sync.Mutex
	clientOf  = map[string]clients.Client{}
)

type labelJob struct {
	id    string
	label sessionlabel.Label
}

func pendingLabels(cfg config.Config, meta *metadata.Store, groups []domain.Group) []labelJob {
	chosen := meta.ColorChoices()
	labelsMu.Lock()
	defer labelsMu.Unlock()
	var jobs []labelJob
	live := map[string]bool{}
	for _, g := range groups {
		project := meta.DisplayName(g.Path, pathutil.FriendlyName(g.Path))
		for _, s := range g.Sessions {
			if !s.Live {
				continue
			}
			live[s.ID] = true
			l := sessionlabel.Build(cfg.Clients, chosen, s.DisplayPath(), project, displayTitle(s))
			if labelsApplied[s.ID] == l.Key() {
				continue
			}
			labelsApplied[s.ID] = l.Key()
			jobs = append(jobs, labelJob{id: s.ID, label: l})
		}
	}
	// A session that stops and starts again is labelled again.
	for id := range labelsApplied {
		if !live[id] {
			delete(labelsApplied, id)
		}
	}
	return jobs
}

func init() {
	RegisterLoadedObserver(func(cfg config.Config, groups []domain.Group) tea.Cmd {
		meta, _ := metadata.Load()
		jobs := pendingLabels(cfg, meta, groups)
		if len(jobs) == 0 {
			return nil
		}
		headers := cfg.Terminal.Headers()
		return func() tea.Msg {
			m := wm.Detect(focusEnv())
			d, canDecorate := m.(wm.Decorator)
			for _, j := range jobs {
				_ = sessionlabel.WriteStatus(j.id, j.label)
				if headers && canDecorate {
					// Sessions not opened from claudio have no window
					// identity; their header simply cannot be set.
					_ = d.Decorate(wm.ForSession(j.id), j.label.Decoration())
				}
			}
			return nil
		}
	})

	// The client of every session is resolved with each refresh, off the
	// UI goroutine, so the describe card never reads files while drawing.
	RegisterSessionEnricher(func(sessions []domain.SessionSummary) {
		cfg, _ := config.Load()
		meta, _ := metadata.Load()
		chosen := meta.ColorChoices()
		m := make(map[string]clients.Client, len(sessions))
		for _, s := range sessions {
			dir := s.DisplayPath()
			m[s.ID] = clients.Resolve(cfg.Clients, chosen, dir, meta.DisplayName(dir, pathutil.FriendlyName(dir)))
		}
		clientsMu.Lock()
		clientOf = m
		clientsMu.Unlock()
	})

	RegisterSessionCardLines(func(s domain.SessionSummary) []CardLine {
		clientsMu.Lock()
		c, ok := clientOf[s.ID]
		clientsMu.Unlock()
		if !ok {
			return nil
		}
		return []CardLine{{Label: "Client:", Value: c.Name}, {Label: "Colour:", Value: c.Background + "  (" + colorSourceText[c.Source] + ")"}}
	})
}
