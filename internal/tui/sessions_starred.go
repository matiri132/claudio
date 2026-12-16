package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Starred sessions live in the activity panel of the home screen (see
// sessions_activity.go): they are always listed there, and the first nine
// in display order carry a number key. 1..9 resumes one, Shift+1..9 takes
// its star away, and [s] toggles the star of the session under the cursor.

// shiftDigitIndex maps a US-keyboard shifted digit symbol to a 0-based
// index (Shift+1 → 0). Returns -1 for non-matches (defensive — the
// caller already gates on the literal characters). On non-US layouts the
// Shift+N keystrokes may produce different symbols and won't reach the
// caller; users on those layouts need the `:` command instead until we
// add a layout-agnostic mapping (see BACKLOG.md).
func shiftDigitIndex(s string) int {
	const us = "!@#$%^&*("
	return strings.IndexByte(us, s[0])
}

// toggleStarOnCursor flips the star bit on the session under the cursor
// (in detail view) or the described session (in describe-session view).
func (v *SessionsView) toggleStarOnCursor() tea.Cmd {
	s := v.CursorSession()
	if s == nil {
		v.Warn("[s] needs a session row")
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	wasStarred := v.meta.IsStarred(s.ID)
	if err := v.meta.ToggleStar(s.ID); err != nil {
		v.Error("toggle star failed: " + err.Error())
		return nil
	}
	if wasStarred {
		v.Info("unstarred " + truncate(displayTitle(*s), 40))
	} else {
		v.Info("starred " + truncate(displayTitle(*s), 40))
	}
	v.refreshActivity()
	v.rebuildTable()
	return nil
}

// unstarStarredAt is the Shift+1..9 handler: removes the star from the
// session with number key n in the activity panel. The numbers that follow
// move up by one.
func (v *SessionsView) unstarStarredAt(n int) tea.Cmd {
	s := v.activityStarred(n)
	if s == nil {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	if err := v.meta.ToggleStar(s.ID); err != nil {
		v.Error("unstar failed: " + err.Error())
		return nil
	}
	v.Info("unstarred " + truncate(displayTitle(*s), 40))
	v.refreshActivity()
	v.rebuildTable()
	return nil
}

// resumeStarred is the 1..9 handler on the home screen: opens the session
// with number key n in the activity panel, like Enter on its card.
func (v *SessionsView) resumeStarred(n int) tea.Cmd {
	s := v.activityStarred(n)
	if s == nil {
		return nil
	}
	return v.openSession(*s)
}
