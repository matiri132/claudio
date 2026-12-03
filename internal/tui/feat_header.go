package tui

import (
	"fmt"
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
	chosen := meta.ClientColors()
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
		chosen := meta.ClientColors()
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
		return []CardLine{{Label: "Client:", Value: c.Name + "  " + c.Background}}
	})

	RegisterCommand(Command{
		Names: []string{"color", "colour"},
		Usage: ":color [#hex]",
		Help:  "show or set the client colour under the cursor (#rrggbb, or reset)",
		Run: func(a *App, rest string) tea.Cmd {
			dir, project := "", ""
			if s := a.Sessions().CursorSession(); s != nil {
				dir, project = s.DisplayPath(), pathutil.FriendlyName(s.DisplayPath())
			} else if g := a.Sessions().CursorGroup(); g != nil {
				dir, project = g.Path, pathutil.FriendlyName(g.Path)
			}
			if dir == "" {
				a.Sessions().Warn(":color needs a project or session under the cursor")
				return nil
			}
			meta := a.Sessions().meta
			if meta != nil {
				project = meta.DisplayName(dir, project)
			}
			cfg := a.Config()
			name := clients.Name(cfg.Clients, dir, project)
			current := clients.Resolve(cfg.Clients, meta.ClientColors(), dir, project)
			switch rest {
			case "":
				a.Sessions().Info(fmt.Sprintf("client %s: %s", name, current.Background))
				return nil
			case "reset":
				return func() tea.Msg {
					if err := meta.SetClientColor(name, ""); err != nil {
						return ResultMsg{Err: "color: " + err.Error()}
					}
					return ResultMsg{Info: "client " + name + " back to its default colour", Reload: true}
				}
			}
			color, ok := clients.NormalizeColor(rest)
			if !ok {
				a.Sessions().Warn(":color #rrggbb  (for example :color #7aa2f7), or :color reset")
				return nil
			}
			return func() tea.Msg {
				if err := meta.SetClientColor(name, color); err != nil {
					return ResultMsg{Err: "color: " + err.Error()}
				}
				return ResultMsg{Info: "client " + name + " is now " + color, Reload: true}
			}
		},
	})
}
