package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/titles"
)

// Tickets of a session: their own column in the session list, and :ticket
// to add, remove or promote one without retyping the whole title.

// ticketColWidth fits a main ticket such as "PLATFORM-1234" plus " +2".
const ticketColWidth = 17

// ticketCell is the TICKET column: the main ticket and, when there are
// more, how many.
func ticketCell(s domain.SessionSummary) string {
	if len(s.Tickets) == 0 {
		return ""
	}
	cell := s.Tickets[0]
	if extra := len(s.Tickets) - 1; extra > 0 {
		suffix := fmt.Sprintf(" +%d", extra)
		return truncate(cell, ticketColWidth-1-len(suffix)) + suffix
	}
	return truncate(cell, ticketColWidth-1)
}

// titleCell is the TITLE column. The tickets have their own column, so
// the title shows the summary alone and keeps its width for words.
func titleCell(s domain.SessionSummary) string {
	if len(s.Tickets) == 0 {
		return displayTitle(s)
	}
	if _, summary := titles.Parse(displayTitle(s)); summary != "" {
		return summary
	}
	// A title made only of tickets: better repeated than an empty cell.
	return displayTitle(s)
}

// ticketBase is the title :ticket edits: the session's own title, or the
// generated one when it has none, so adding a ticket keeps the summary the
// user has been seeing.
func ticketBase(s domain.SessionSummary) string {
	if s.CustomTitle != "" {
		return s.CustomTitle
	}
	if s.Title == "(untitled)" {
		return ""
	}
	return s.Title
}

const ticketUsage = ":ticket add KEY.. | rm KEY.. | main KEY"

func init() {
	RegisterCommand(Command{
		Names: []string{"ticket", "tickets"},
		Usage: ":ticket add|rm|main KEY",
		Help:  "add or remove tickets of the session, or make one the main ticket",
		Run: func(a *App, rest string) tea.Cmd {
			s := a.Sessions().CursorSession()
			if s == nil {
				a.Sessions().Warn(":ticket needs a session under the cursor (open a project first)")
				return nil
			}
			fields := strings.Fields(rest)
			if len(fields) == 0 {
				if len(s.Tickets) == 0 {
					a.Sessions().Info("no tickets on this session — " + ticketUsage)
				} else {
					a.Sessions().Info("tickets: " + strings.Join(s.Tickets, ", ") + " (main: " + s.Tickets[0] + ")")
				}
				return nil
			}
			verb := fields[0]
			var keys []string
			for _, w := range fields[1:] {
				k := titles.NormalizeKey(w)
				if !titles.IsTicket(k) {
					a.Sessions().Warn(fmt.Sprintf("%q is not an issue key (expected something like ACME-118)", w))
					return nil
				}
				keys = append(keys, k)
			}
			if len(keys) == 0 {
				a.Sessions().Warn(ticketUsage)
				return nil
			}

			base := ticketBase(*s)
			var title, done string
			switch verb {
			case "add":
				title = titles.WithAdded(base, keys...)
				done = "added " + strings.Join(keys, ", ")
			case "rm", "remove", "del":
				var missing []string
				title, missing = titles.WithRemoved(base, keys...)
				if len(missing) == len(keys) {
					a.Sessions().Warn("not a ticket of this session: " + strings.Join(missing, ", "))
					return nil
				}
				done = "removed tickets"
				if len(missing) > 0 {
					done += " (not present: " + strings.Join(missing, ", ") + ")"
				}
			case "main":
				if len(keys) != 1 {
					a.Sessions().Warn(":ticket main takes exactly one key")
					return nil
				}
				title = titles.WithMain(base, keys[0])
				done = keys[0] + " is now the main ticket"
			default:
				a.Sessions().Warn(ticketUsage)
				return nil
			}
			if title == base {
				a.Sessions().Info("nothing to change")
				return nil
			}
			if title == "" {
				// Removing the only ticket of a title that was nothing but
				// tickets would leave no title to write.
				a.Sessions().Warn("that would leave the session without a title; use :title <text> instead")
				return nil
			}

			id, path, live := s.ID, s.FilePath, s.Live
			return func() tea.Msg {
				outcome, err := titles.Set(id, path, title, live)
				if err != nil {
					return ResultMsg{Err: "ticket: " + err.Error()}
				}
				if outcome == titles.Deferred {
					done += "; it reaches `claude --resume` when the session ends"
				}
				return ResultMsg{Info: done, Reload: true}
			}
		},
	})
}
