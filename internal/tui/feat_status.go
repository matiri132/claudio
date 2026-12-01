package tui

import (
	"fmt"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/status"
)

// Session status: what each live session is doing, from the status hooks
// (internal/status). Shown as the glyph of the first column, as a count in
// the status bar and as a row of the describe card.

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

	sessionMarker = func(s domain.SessionSummary) string {
		if g := statusGlyph(s.Status); g != "" {
			return g
		}
		if s.Live {
			return liveGlyph
		}
		return idleGlyph
	}

	// A project shows the most urgent thing among its sessions: someone
	// waiting for an answer beats work in progress, which beats a finished
	// turn nobody looked at.
	groupMarker = func(g domain.Group) string {
		best := ""
		rank := map[string]int{domain.StatusWaiting: 3, domain.StatusWorking: 2, domain.StatusDone: 1}
		for _, s := range g.Sessions {
			if rank[s.Status] > rank[best] {
				best = s.Status
			}
		}
		if glyph := statusGlyph(best); glyph != "" {
			return glyph
		}
		if g.LiveSessions > 0 {
			return liveGlyph
		}
		return " "
	}

	RegisterStatusBarPart(func(groups []domain.Group) string {
		waiting := 0
		for _, g := range groups {
			for _, s := range g.Sessions {
				if s.Status == domain.StatusWaiting {
					waiting++
				}
			}
		}
		if waiting == 0 {
			return ""
		}
		return fmt.Sprintf("%d waiting", waiting)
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
