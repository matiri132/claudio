package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/tui/table"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

func (v *SessionsView) rebuildTable() {
	height := 20
	if v.height > 0 {
		height = v.tableViewportHeight()
	}
	var cols []table.Column
	var rows []table.Row
	switch v.mode {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate, modeNew:
		cols = groupColumns(v.width)
		rows = v.groupRows()
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		cols = detailColumns(v.width)
		if v.selected != nil {
			rows = v.detailRows(v.selected.Sessions)
		}
	case modeTrash, modeConfirmRestore:
		cols = trashColumns(v.width)
		rows = v.trashRows()
	case modeRoadmap:
		cols = roadmapColumns(v.width)
		rows = v.roadmapRows()
	case modeMove, modeConfirmMove:
		cols = moveColumns(v.width)
		rows = v.moveRows()
	}

	layoutKey := columnLayoutKey(v.mode)
	prevKey := columnLayoutKey(v.lastBuiltMode)
	if !v.tableInitialized || layoutKey != prevKey {
		t := table.New(
			table.WithColumns(cols),
			table.WithRows(rows),
			table.WithFocused(true),
			table.WithHeight(height),
		)
		st := table.DefaultStyles()
		st.Header = st.Header.
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("240")).
			BorderBottom(true).
			Bold(true)
		st.Selected = st.Selected.
			Foreground(lipgloss.Color("229")).
			Background(lipgloss.Color("57")).
			Bold(true)
		t.SetStyles(st)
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
	v.lastBuiltMode = v.mode
	v.restoreCursor()
	// The table is created before the first load, when it has no rows, and
	// bubbles clamps the cursor to -1 in that state. Without this, Enter and
	// d are ignored on a fresh start until the cursor is moved by hand.
	if v.table.Cursor() < 0 && len(v.table.Rows()) > 0 {
		v.table.SetCursor(0)
	}
}

func columnLayoutKey(m viewMode) int {
	switch m {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate, modeNew:
		return 1
	case modeDetail, modeDescribeSession, modeConfirmDelete:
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
	case modeGroups:
		if idx >= 0 && idx < len(v.displayRows) {
			dr := v.displayRows[idx]
			if dr.kind == rowUserGroup {
				v.cursorUserGroup = dr.userGroup.Name
				v.cursorGroupPath = ""
			} else if dr.kind == rowAutoGroup {
				v.cursorGroupPath = dr.autoGroup.Path
				v.cursorUserGroup = ""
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

func (v *SessionsView) restoreCursor() {
	switch v.mode {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate:
		if v.cursorUserGroup != "" {
			for i, dr := range v.displayRows {
				if dr.kind == rowUserGroup && dr.userGroup.Name == v.cursorUserGroup {
					v.table.SetCursor(i)
					return
				}
			}
		}
		if v.cursorGroupPath == "" {
			return
		}
		for i, dr := range v.displayRows {
			if dr.kind == rowAutoGroup && dr.autoGroup.Path == v.cursorGroupPath {
				v.table.SetCursor(i)
				return
			}
		}
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		if v.cursorSessionID == "" || v.selected == nil {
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
// current terminal height, accounting for the banner (if visible), the
// mode-header line, the body box border, the optional toast line, the
// status bar, and the footer line.
func (v *SessionsView) tableViewportHeight() int {
	chrome := 6 // mode header + toast + status + footer + safety
	if v.bannerVisible() {
		chrome += bannerHeight()
	}
	if v.shouldBoxBody() {
		chrome += 2 // body box top + bottom border
	}
	// Starred panel renders above the body in any listing mode (groups,
	// detail, trash) as long as the user hasn't hidden it. Each visible
	// row plus 2 border lines plus possible overflow footer count
	// against the available viewport height.
	if v.starredPanelMode() && !v.hideStarred && len(v.starredSessions) > 0 && v.width >= 60 {
		rows := len(v.starredSessions)
		if rows > starredVisible {
			rows = starredVisible + 1 // visible rows + overflow footer
		}
		chrome += rows + 2
	}
	chrome += len(v.mainPanelLines())
	return maxInt(5, v.height-chrome)
}

func ageOrDash(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return humanAge(timeNow().Sub(t))
}

func detailColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 2},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 28},
		{Title: "TICKET", Width: ticketColWidth},
		{Title: "TITLE", Width: 32},
		{Title: "MODEL", Width: 16},
		{Title: "CTX", Width: 5},
		{Title: "TURNS", Width: 6},
		{Title: "TOKENS", Width: 10},
		{Title: "LAST", Width: 8},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{1, 2, 4}, []int{10, 15, 20})
}

func (v *SessionsView) detailRows(ss []domain.SessionSummary) []table.Row {
	rows := make([]table.Row, 0, len(ss))
	project := ""
	if v.selected != nil {
		project = pathutil.FriendlyName(v.selected.Path)
		if v.meta != nil {
			project = v.meta.DisplayName(v.selected.Path, project)
		}
	}
	for _, s := range ss {
		marker := sessionMarker(s)
		ctx := "—"
		if s.ContextPct != nil {
			ctx = fmt.Sprintf("%.0f%%", *s.ContextPct)
		}
		rows = append(rows, table.Row{
			marker,
			colorName(truncate(pathutil.FriendlyName(s.DisplayPath()), 17), v.colorOf(s.DisplayPath(), project).Background),
			truncate(pathutil.Display(s.DisplayPath()), 27),
			ticketCell(s),
			truncate(titleCell(s), 31),
			truncate(shortModel(s.Model), 15),
			ctx,
			fmt.Sprintf("%d", s.Turns),
			humanInt(s.TotalTokens()),
			humanAge(timeNow().Sub(s.LastActivity)),
		})
	}
	return rows
}
