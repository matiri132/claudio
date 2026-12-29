package tui

import (
	"slices"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/tui/table"
	"github.com/matiri132/claudio/internal/tui/theme"
)

// tableMode is the view whose table is on screen: the mode itself, or
// the project table a card or a flow was opened over. modeGroups when no
// table is on screen; the tree draws itself.
func (v *SessionsView) tableMode() viewMode {
	switch v.mode {
	case modeProjects, modeDetail, modeTrash, modeConfirmRestore, modeRoadmap, modeMove, modeConfirmMove:
		return v.mode
	case modeHelp:
		return modeGroups
	}
	return v.listMode
}

// rebuildTable refreshes the table on screen: a project table, the trash,
// the move browser or the roadmap.
func (v *SessionsView) rebuildTable() {
	var cols []table.Column
	var rows []table.Row
	mode := v.tableMode()
	switch mode {
	case modeProjects:
		// Two cells narrower than the screen: the titled box keeps a
		// space inside each border, as the tree's.
		cols = groupColumns(v.width - 2)
		rows = v.groupRows()
	case modeDetail:
		cols = detailColumns(v.width - 2)
		rows = v.detailRows()
	case modeTrash, modeConfirmRestore:
		cols = trashColumns(v.width)
		rows = v.trashRows()
	case modeRoadmap:
		cols = roadmapColumns(v.width)
		rows = v.roadmapRows()
	case modeMove, modeConfirmMove:
		cols = moveColumns(v.width)
		rows = v.moveRows()
	default:
		return
	}
	height := 20
	if v.height > 0 {
		height = v.tableViewportHeight()
	}

	layoutKey := columnLayoutKey(mode)
	prevKey := columnLayoutKey(v.lastBuiltMode)
	if !v.tableInitialized || layoutKey != prevKey {
		t := table.New(
			table.WithColumns(cols),
			table.WithRows(rows),
			table.WithFocused(true),
			table.WithHeight(height),
		)
		t.SetStyles(tableStyles())
		v.table = t
		v.tableInitialized = true
	} else {
		// Same layout — keep the existing table.Model (and its cursor)
		// and just refresh columns (widths may have changed on resize),
		// rows, and the viewport height.
		v.table.SetColumns(cols)
		v.table.SetRows(rows)
		v.table.SetHeight(height)
	}
	v.lastBuiltMode = mode
	v.restoreCursor(mode)
	// The table is created before the first load, when it has no rows, and
	// bubbles clamps the cursor to -1 in that state. Without this, Enter and
	// d are ignored on a fresh start until the cursor is moved by hand.
	if v.table.Cursor() < 0 && len(v.table.Rows()) > 0 {
		v.table.SetCursor(0)
	}
	// Track where the cursor landed, which may not be the row it was on
	// (a project gone into a folded group).
	v.captureCursor()
}

// tableStyles are the styles of the tables.
func tableStyles() table.Styles {
	st := table.DefaultStyles()
	st.Header = st.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(theme.Border).
		BorderBottom(true).
		Bold(true)
	st.Selected = st.Selected.
		Foreground(theme.SelectedFg).
		Background(theme.SelectedBg).
		Bold(true)
	return st
}

func columnLayoutKey(m viewMode) int {
	switch m {
	case modeProjects:
		return 1
	case modeDetail:
		return 2
	case modeTrash, modeConfirmRestore:
		return 3
	case modeMove, modeConfirmMove:
		return 4
	case modeRoadmap:
		return 5
	}
	return 0
}

func (v *SessionsView) captureCursor() {
	if !v.tableInitialized {
		return
	}
	idx := v.table.Cursor()
	if idx < 0 {
		return
	}
	switch v.mode {
	case modeProjects:
		if idx < len(v.projectRows) {
			r := v.projectRows[idx]
			v.cursorUserGroup, v.cursorGroupPath = "", ""
			if r.user != nil {
				v.cursorUserGroup = r.user.Name
			} else {
				v.cursorGroupPath = r.group.Path
			}
		}
	case modeDetail:
		if v.selected != nil && idx < len(v.selected.Sessions) {
			v.cursorSessionID = v.selected.Sessions[idx].ID
		}
	case modeTrash:
		if idx < len(v.trashEntries) {
			v.cursorTrashID = v.trashEntries[idx].SessionID
		}
	case modeRoadmap:
		if idx >= 0 && idx < len(v.roadmapItems) {
			v.cursorRoadmapID = v.roadmapItems[idx].ID
		}
	case modeMove:
		if idx >= 0 && idx < len(v.moveRowItems) {
			if it := v.moveRowItems[idx]; it.kind == moveRowDir {
				v.cursorMoveName = it.entry.Name
			} else {
				v.cursorMoveName = ""
			}
		}
	}
}

func (v *SessionsView) restoreCursor(mode viewMode) {
	switch mode {
	case modeProjects:
		for i, r := range v.projectRows {
			if r.user != nil && r.user.Name == v.cursorUserGroup ||
				r.group != nil && v.cursorUserGroup == "" && r.group.Path == v.cursorGroupPath {
				v.table.SetCursor(i)
				return
			}
		}
		// The project went into a folded group (:group add): the cursor
		// goes to the group.
		for i, r := range v.projectRows {
			if r.user != nil && slices.ContainsFunc(r.user.Members, func(g *domain.Group) bool { return g.Path == v.cursorGroupPath }) {
				v.table.SetCursor(i)
				return
			}
		}
	case modeDetail:
		if v.selected == nil {
			return
		}
		if v.cursorSessionID == "" {
			v.table.SetCursor(0)
			return
		}
		for i, s := range v.selected.Sessions {
			if s.ID == v.cursorSessionID {
				v.table.SetCursor(i)
				return
			}
		}
	case modeTrash, modeConfirmRestore:
		if v.cursorTrashID == "" {
			return
		}
		for i, e := range v.trashEntries {
			if e.SessionID == v.cursorTrashID {
				v.table.SetCursor(i)
				return
			}
		}
	case modeRoadmap:
		if v.cursorRoadmapID == "" {
			return
		}
		for i, it := range v.roadmapItems {
			if it.ID == v.cursorRoadmapID {
				v.table.SetCursor(i)
				return
			}
		}
	case modeMove, modeConfirmMove:
		if v.cursorMoveName == "" {
			v.table.SetCursor(0)
			return
		}
		for i, it := range v.moveRowItems {
			if it.kind == moveRowDir && it.entry.Name == v.cursorMoveName {
				v.table.SetCursor(i)
				return
			}
		}
		v.table.SetCursor(0)
	}
}

// scaleCols distributes the difference between the table interior width
// target and the sum of baseline column widths across a set of flexible
// columns (by index). When the terminal is wider than baseline, surplus
// is added; when narrower, flexible columns shrink down to their min.
func scaleCols(base []table.Column, target int, flexIdx []int, flexMin []int) []table.Column {
	out := append([]table.Column(nil), base...)
	if target <= 0 || len(flexIdx) == 0 {
		return out
	}
	baseline := 0
	for _, c := range base {
		baseline += c.Width
	}
	diff := target - baseline
	if diff > 0 {
		share := diff / len(flexIdx)
		remainder := diff - share*len(flexIdx)
		for i, idx := range flexIdx {
			add := share
			if i == len(flexIdx)-1 {
				add += remainder
			}
			out[idx].Width += add
		}
	} else if diff < 0 {
		need := -diff
		for i, idx := range flexIdx {
			if need <= 0 {
				break
			}
			room := out[idx].Width - flexMin[i]
			if room <= 0 {
				continue
			}
			cut := room
			if cut > need {
				cut = need
			}
			out[idx].Width -= cut
			need -= cut
		}
	}
	return out
}

// tableInterior returns the column-sum target so the table fits inside the
// body box at the current terminal width. Accounts for the body box border
// (2 chars) and bubbles/table's per-cell padding (2 chars × ncols).
func tableInterior(termWidth, ncols int) int {
	if termWidth <= 0 {
		return 0
	}
	return termWidth - 2 - 2*ncols
}

// tableViewportHeight computes how many rows the table can use given the
// current terminal height: what listChrome leaves.
func (v *SessionsView) tableViewportHeight() int {
	return maxInt(5, v.height-v.listChrome())
}

// listChrome is the number of rows around the table: the header, the body
// box border, the toast and the footer.
func (v *SessionsView) listChrome() int {
	chrome := frameChrome + 1 // + a row of slack, as before the header
	if v.shouldBoxBody() || v.inTitledTable() {
		chrome += 2 // body box top + bottom border
	}
	return chrome
}

func ageOrDash(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return humanAge(timeNow().Sub(t))
}
