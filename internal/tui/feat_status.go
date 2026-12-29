package tui

import (
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/status"
)

// Session status: what each live session is doing, from the status hooks
// (internal/status). Shown in each session row of the tree, as counts in
// the header and as a row of the describe card.

const (
	workingGlyph = "◐"
	waitingGlyph = "!"
	doneGlyph    = "✓"
)

func statusGlyph(st string) string {
	switch st {
	case domain.StatusWaiting:
		return waitingGlyph
	case domain.StatusWorking:
		return workingGlyph
	case domain.StatusDone:
		return doneGlyph
	}
	return ""
}

func init() {
	RegisterSessionEnricher(func(sessions []domain.SessionSummary) {
		states := status.ReadAll()
		if len(states) == 0 {
			return
		}
		for i := range sessions {
			if st, ok := states[sessions[i].ID]; ok {
				sessions[i].Status = status.Effective(st.Status, sessions[i].Live)
				if sessions[i].Status != "" {
					sessions[i].StatusSince = st.Since
				}
			}
		}
	})

	RegisterSessionCardLines(func(s domain.SessionSummary) []CardLine {
		if s.Status == "" {
			return nil
		}
		value := status.Describe(s.Status)
		if !s.StatusSince.IsZero() {
			value += " (for " + humanAge(timeNow().Sub(s.StatusSince)) + ")"
		}
		return []CardLine{{Label: "Activity:", Value: value}}
	})
}
