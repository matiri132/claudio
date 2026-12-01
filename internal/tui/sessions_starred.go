package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

// starredPanelMode reports whether the panel is allowed to render in the
// current view (overlay/card modes hide it to keep the focus on the
// modal). The user-toggle `hideStarred` is checked separately so the
// status-bar indicator can fire without the panel itself rendering.
func (v *SessionsView) starredPanelMode() bool {
	switch v.mode {
	case modeGroups, modeDetail, modeTrash, modeConfirmGroupDelete:
		return true
	}
	return false
}

// renderStarredBox produces the gold-bordered "★ Starred" panel above
// the body. Renders in any listing mode (groups / detail / trash) when
// the user hasn't hidden it via `:starred`. Each row is a numbered
// shortcut (1..9 resume, Shift+1..9 unstar) plus project / title / model
// / tokens / last-activity. Above starredVisible, a "+N more" footer
// line surfaces the overflow without growing the box past 9 rows.
func (v *SessionsView) renderStarredBox() string {
	if len(v.starredSessions) == 0 {
		return ""
	}
	if !v.starredPanelMode() {
		return ""
	}
	if v.hideStarred {
		return ""
	}
	if v.width < 60 {
		return ""
	}

	// Frame width is v.width-2 (so border lands at exactly v.width);
	// inner content area is that minus 2 padding cells.
	frameWidth := v.width - 2
	inner := frameWidth - 2

	visible := v.starredSessions
	overflow := 0
	if len(visible) > starredVisible {
		overflow = len(visible) - starredVisible
		visible = visible[:starredVisible]
	}

	rows := make([]string, 0, len(visible)+1)
	for i, s := range visible {
		rows = append(rows, formatStarredRow(i+1, s, inner))
	}
	if overflow > 0 {
		msg := fmt.Sprintf("+ %d more starred (open project to see)", overflow)
		rows = append(rows, lipgloss.NewStyle().Faint(true).Render(ansi.Truncate(msg, inner, "")))
	}

	body := strings.Join(rows, "\n")
	return starredBoxStyle.Width(frameWidth).Render(body)
}

// formatStarredRow lays out one starred-session row inside the panel.
// The contract: NEVER wrap. Timestamp stays glued to the right edge;
// title takes whatever is left after fixed columns. As `inner` shrinks
// we drop optional columns in priority order (model → tokens → project)
// and finally truncate the title down to a minimum.
//
// Columns are built as plain text padded with `ansi.StringWidth`-aware
// helpers so wide glyphs (★, ●) don't desync the alignment. Lipgloss
// styles are only applied at the very end to spans whose visual width
// we already know.
func formatStarredRow(num int, s domain.SessionSummary, inner int) string {
	const (
		hotkeyW = 3 // " 1 "
		starW   = 1 // "★"
		markerW = 1 // "●" or " "
		projW   = 16
		modelW  = 10
		tokensW = 7
		gapW    = 2 // standard inter-column gap
	)

	last := humanAge(timeNow().Sub(s.LastActivity))
	lastW := ansi.StringWidth(last)
	tokens := humanInt(s.TotalTokens())
	model := shortModel(s.Model)
	project := pathutil.FriendlyName(s.DisplayPath())

	// Mandatory: hotkey [sp] star [sp] marker [gap] title [gap] last
	// = 3+1+1+1+1+2+T+2+lastW
	mandatoryFixed := hotkeyW + 1 + starW + 1 + markerW + gapW + gapW + lastW
	titleBudget := inner - mandatoryFixed

	showProject := titleBudget-(projW+gapW) >= 12 // need >=12 cells left for title
	if showProject {
		titleBudget -= projW + gapW
	}
	showTokens := titleBudget-(tokensW+gapW) >= 12
	if showTokens {
		titleBudget -= tokensW + gapW
	}
	showModel := titleBudget-(modelW+gapW) >= 16
	if showModel {
		titleBudget -= modelW + gapW
	}
	if titleBudget < 4 {
		titleBudget = 4
	}

	marker := " "
	if s.Live {
		marker = sessionMarker(s)
	}

	title := displayTitle(s)
	if title == "" {
		title = "(untitled)"
	}

	// Build raw (unstyled) row left-to-right, padded to known visual widths.
	var b strings.Builder
	b.WriteString(starHotkeyStyle.Render(fmt.Sprintf(" %d ", num)))
	b.WriteString(" ")
	b.WriteString(starGlyphStyle.Render("★"))
	b.WriteString(" ")
	b.WriteString(marker)
	b.WriteString("  ")
	if showProject {
		b.WriteString(padRightVisual(project, projW))
		b.WriteString("  ")
	}
	b.WriteString(padRightVisual(title, titleBudget))
	if showModel {
		b.WriteString("  ")
		b.WriteString(padRightVisual(model, modelW))
	}
	if showTokens {
		b.WriteString("  ")
		b.WriteString(padLeftVisual(tokens, tokensW))
	}
	b.WriteString("  ")
	b.WriteString(last)

	// Safety net: should already be inner cells wide, but if integer math
	// drifted (e.g. wide glyph in a project name) ansi.Truncate guarantees
	// no overflow past the right border.
	return ansi.Truncate(b.String(), inner, "")
}

// shiftDigitIndex maps a US-keyboard shifted digit symbol to a 0-based
// starred-panel index. Returns -1 for non-matches (defensive — the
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
	v.refreshStarred()
	v.rebuildTable()
	return nil
}

// ToggleStarredVisible hides or shows the ★ Starred panel and persists
// the choice. Invoked from the `:starred` command. If no starred
// sessions exist the toggle still flips (so the panel reappears once
// the user adds one) but a hint toast tells them nothing will change
// visually until they star something.
func (v *SessionsView) ToggleStarredVisible() {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	hidden, err := v.meta.ToggleStarredVisible()
	if err != nil {
		v.Error("save failed: " + err.Error())
		return
	}
	v.hideStarred = hidden
	if hidden {
		if len(v.starredSessions) > 0 {
			v.Info(fmt.Sprintf("starred panel hidden (★: %d in status bar)", len(v.starredSessions)))
		} else {
			v.Info("starred panel hidden")
		}
	} else {
		if len(v.starredSessions) > 0 {
			v.Info("starred panel visible")
		} else {
			v.Info("starred panel visible (no starred sessions yet — press [s] on a session)")
		}
	}
	v.rebuildTable()
}

// unstarStarredAt is the Shift+1..9 handler: removes the star from the
// Nth currently-visible starred session. Operates on the same ordered
// slice as resumeStarred so the numbering stays consistent. After
// unstarring, the panel re-derives and the rows shift up.
func (v *SessionsView) unstarStarredAt(idx int) tea.Cmd {
	if idx < 0 || idx >= len(v.starredSessions) {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	s := v.starredSessions[idx]
	if err := v.meta.ToggleStar(s.ID); err != nil {
		v.Error("unstar failed: " + err.Error())
		return nil
	}
	v.Info("unstarred " + truncate(displayTitle(s), 40))
	v.refreshStarred()
	v.rebuildTable()
	return nil
}

// resumeStarred is the 1..9 hotkey handler in modeGroups: resumes the Nth
// starred session (sorted by recency). Refuses to resume live sessions,
// like the normal Enter path.
func (v *SessionsView) resumeStarred(idx int) tea.Cmd {
	if idx < 0 || idx >= len(v.starredSessions) {
		return nil
	}
	s := v.starredSessions[idx]
	if s.Live {
		v.Warn(fmt.Sprintf("session is live (pid %d) — refusing to resume", s.LivePID))
		return nil
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = s.ProjectDecoded
	}
	v.refreshing = true
	return tea.Batch(resumeCmd(v.cfg, cwd, s.ID), spinnerTickCmd())
}

// refreshStarred re-derives v.starredSessions from the current groups
// (cross-product against meta.StarredIDs). Called after each load and
// after toggleStar so the starred box reflects the latest state without
// a separate refresh cycle. Sorted by LastActivity desc; only the top
// starredVisible appear with hotkeys.
func (v *SessionsView) refreshStarred() {
	v.starredSessions = nil
	if v.meta == nil {
		return
	}
	ids := v.meta.StarredIDs()
	if len(ids) == 0 {
		return
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for _, g := range v.groups {
		for _, s := range g.Sessions {
			if set[s.ID] {
				v.starredSessions = append(v.starredSessions, s)
			}
		}
	}
	sort.Slice(v.starredSessions, func(i, j int) bool {
		return v.starredSessions[i].LastActivity.After(v.starredSessions[j].LastActivity)
	})
}

// starredVisible caps how many starred rows render in the box (and how
// many get 1..N hotkeys). Beyond this, a "+N more" footer appears.
const starredVisible = 9
