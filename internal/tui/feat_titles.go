package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/titles"
)

// Session titles and tickets: the user's own title replaces Claude's
// generated one everywhere, its leading issue keys become the session's
// tickets, and :title sets it from claudio.

func init() {
	RegisterSessionEnricher(func(sessions []domain.SessionSummary) {
		pending := map[string]bool{}
		for _, id := range titles.PendingIDs() {
			pending[id] = true
		}
		for i := range sessions {
			s := &sessions[i]
			// A title set while the session was running is written to the
			// transcript at the first refresh that finds it stopped.
			if pending[s.ID] && !s.Live {
				_ = titles.Flush(s.ID, s.FilePath)
			}
			s.CustomTitle = titles.Effective(s.ID, s.CustomTitle)
			s.Tickets, _ = titles.Parse(s.CustomTitle)
		}
	})

	RegisterSessionCardLines(func(s domain.SessionSummary) []CardLine {
		if len(s.Tickets) == 0 {
			return nil
		}
		return []CardLine{{Label: "Tickets:", Value: strings.Join(s.Tickets, ", ")}}
	})

	RegisterCommand(Command{
		Names: []string{"title"},
		Usage: ":title <text>",
		Help:  "set the session title (leading KEY-123 words become its tickets)",
		Run: func(a *App, rest string) tea.Cmd {
			s := a.Sessions().CursorSession()
			if s == nil {
				a.Sessions().Warn(":title needs a session under the cursor (open a project first)")
				return nil
			}
			title := titles.Normalize(rest)
			if title == "" {
				a.Sessions().Warn(":title <text>  (e.g. :title ACME-118 nightly ETL retries)")
				return nil
			}
			id, path, live := s.ID, s.FilePath, s.Live
			return func() tea.Msg {
				outcome, err := titles.Set(id, path, title, live)
				if err != nil {
					return ResultMsg{Err: "title: " + err.Error()}
				}
				if outcome == titles.Deferred {
					return ResultMsg{Info: "title set; it reaches `claude --resume` when the session ends", Reload: true}
				}
				return ResultMsg{Info: "title set: " + truncate(title, 50), Reload: true}
			}
		},
	})
}
