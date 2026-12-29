package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tui/table"
)

// The project view: every project in a table with its sessions, turns,
// tokens and last activity, and Enter on a project lists all its sessions,
// old ones included. It lives beside the session tree; Tab switches
// between the two and claudio opens on the last one used.

// inList reports whether a list has the keys: the tree, the project table
// or the session table of a project.
func (v *SessionsView) inList() bool {
	switch v.mode {
	case modeGroups, modeProjects, modeDetail:
		return true
	}
	return false
}

// setList shows a list and makes it the one that cards, confirmations and
// the other flows go back to.
func (v *SessionsView) setList(m viewMode) {
	v.mode = m
	v.listMode = m
	if m != modeDetail {
		v.selected = nil
	}
	v.rebuildTable()
}

// backToList closes a card, a confirmation or a flow and shows the list it
// was opened from.
func (v *SessionsView) backToList() {
	if v.listMode == modeDetail && v.selected == nil {
		v.listMode = modeProjects
	}
	v.mode = v.listMode
	v.rebuildTable()
}

// toggleView is Tab: from the tree to the project table and back.
func (v *SessionsView) toggleView() {
	v.ShowList(v.mode == modeGroups)
}

// ShowList shows the project table, or the tree, from wherever the view
// is (Tab, :projects, :sessions). The choice is kept, so claudio opens on
// it next time.
func (v *SessionsView) ShowList(projects bool) {
	if v.mode == modeMove || v.mode == modeConfirmMove {
		v.exitMove()
	}
	v.describedGroup, v.describedSession = nil, nil
	view, m := "", modeGroups
	if projects {
		view, m = metadata.ViewProjects, modeProjects
	}
	v.setList(m)
	if v.meta != nil {
		if err := v.meta.SetView(view); err != nil {
			v.Error("save failed: " + err.Error())
		}
	}
}

// openProject is Enter on the project table: the sessions of the project
// under the cursor.
func (v *SessionsView) openProject() {
	g := v.tableGroup()
	if g == nil {
		return
	}
	v.selected = g
	v.cursorSessionID = ""
	v.setList(modeDetail)
}

// tableGroup is the project under the cursor of the project table; nil
// on a user group.
func (v *SessionsView) tableGroup() *domain.Group {
	i := v.table.Cursor()
	if v.mode != modeProjects || i < 0 || i >= len(v.projectRows) {
		return nil
	}
	return v.projectRows[i].group
}

// tableSession is the session under the cursor of a project's table.
func (v *SessionsView) tableSession() *domain.SessionSummary {
	i := v.table.Cursor()
	if v.mode != modeDetail || v.selected == nil || i < 0 || i >= len(v.selected.Sessions) {
		return nil
	}
	return &v.selected.Sessions[i]
}

// handleTableKey handles the keys the two tables add to the common ones.
func (v *SessionsView) handleTableKey(k tea.KeyMsg) (tea.Cmd, bool) {
	switch k.String() {
	case "tab":
		v.toggleView()
	case "enter", "l":
		if v.mode == modeProjects {
			if ug := v.tableUserGroup(); ug != nil {
				v.toggleUserGroup(ug)
			} else {
				v.openProject()
			}
			return nil, true
		}
		if s := v.tableSession(); s != nil {
			return v.openSession(*s), true
		}
	case "esc", "h", "backspace":
		if v.mode == modeDetail {
			v.cursorGroupPath = v.selected.Path
			v.setList(modeProjects)
		}
	case "s":
		if v.mode == modeDetail {
			return v.toggleStarOnCursor(), true
		}
		return nil, false
	case "D":
		if v.mode == modeDetail && v.tableSession() != nil {
			if err := v.RequestDelete(); err != nil {
				v.Warn(err.Error())
			}
		}
	case "j", "k", "g", "G":
		moves := map[string]func(){
			"j": func() { v.table.MoveDown(1) },
			"k": func() { v.table.MoveUp(1) },
			"g": v.table.GotoTop,
			"G": v.table.GotoBottom,
		}
		moves[k.String()]()
		v.captureCursor()
	default:
		return nil, false
	}
	return nil, true
}

// refreshSelected points the open project at its fresh data after a load,
// and leaves it when the project is gone.
func (v *SessionsView) refreshSelected() {
	if v.selected == nil {
		return
	}
	v.selected = findGroup(v.groups, v.selected.Path)
	if v.selected == nil && v.mode == modeDetail {
		v.setList(modeProjects)
	}
}

// groupColumns is the layout of the project table. PROJECT and WORKING
// DIR are flexible; the numeric columns stay fixed.
func groupColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 4},
		{Title: "PROJECT", Width: 22},
		{Title: "WORKING DIR", Width: 40},
		{Title: "SESSIONS", Width: 11},
		{Title: "TURNS", Width: 8},
		{Title: "TOKENS", Width: 12},
		{Title: "LAST", Width: 10},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{1, 2}, []int{12, 15})
}

// groupRows is the user groups, with the projects of the open ones, then
// the projects in no group, as the loader orders them.
func (v *SessionsView) groupRows() []table.Row {
	v.projectRows = v.buildProjectRows()
	rows := make([]table.Row, 0, len(v.projectRows))
	for _, r := range v.projectRows {
		if ug := r.user; ug != nil {
			marker, projects := "▶", plural(len(ug.Members), "project", "projects")+", collapsed"
			if v.expandedGroups[ug.Name] {
				marker, projects = "▼", plural(len(ug.Members), "project", "projects")
			}
			projects = "(" + projects + ")"
			rows = append(rows, table.Row{
				marker,
				truncate(ug.Name, 21),
				truncate(projects, 39),
				sessionCount(ug.LiveSessions, ug.SessionsTot),
				fmt.Sprintf("%d", ug.TurnsTot),
				humanInt(ug.TokensTot),
				ageOrDash(ug.LastActivity),
			})
			continue
		}
		g, indent := r.group, ""
		if r.indent {
			indent = "  "
		}
		name := v.projectName(g.Path)
		rows = append(rows, table.Row{
			indent + groupMarker(*g),
			indent + colorName(truncate(name, 21-len(indent)), v.colorOf(g.Path, name).Background),
			truncate(indent+pathutil.Display(g.Path), 39),
			indent + sessionCount(g.LiveSessions, len(g.Sessions)),
			indent + fmt.Sprintf("%d", g.TotalTurns),
			indent + humanInt(g.TotalTokens),
			indent + humanAge(timeNow().Sub(g.LastActivity)),
		})
	}
	return rows
}

// sessionCount is the SESSIONS cell: "3", or "1/3" when one runs.
func sessionCount(live, total int) string {
	if live > 0 {
		return fmt.Sprintf("%d/%d", live, total)
	}
	return fmt.Sprintf("%d", total)
}

// inTitledTable reports whether a project table is on screen, in its own
// titled box: on its own or under the :new prompt.
func (v *SessionsView) inTitledTable() bool {
	switch v.mode {
	case modeProjects, modeDetail:
		return true
	case modeNew:
		return v.listMode != modeGroups && !v.newAskingTask && !v.newAskingDescription
	}
	return false
}

// renderProjectTable draws the project table, or a project's session
// table, in a box titled like the tree's.
func (v *SessionsView) renderProjectTable() string {
	if v.listMode == modeProjects {
		return v.renderProjectList()
	}
	title := treeTitleStyle.Render("Projects")
	n, one, many := len(v.groups), "project", "projects"
	if v.listMode == modeDetail && v.selected != nil {
		title = faintStyle.Render("Projects ›") + " " + treeTitleStyle.Render(v.projectName(v.selected.Path))
		n, one, many = len(v.selected.Sessions), "session", "sessions"
	}
	right := plural(n, one, many)
	if rows := len(v.table.Rows()); rows > v.table.Height() {
		right = fmt.Sprintf("↕ %d/%d · ", v.table.Cursor()+1, rows) + right
	}
	return titledBox(title, faintStyle.Render(right), strings.Split(v.table.View(), "\n"), v.width, true)
}

// detailColumns is the layout of a project's session table.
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

// detailRows is every session of the open project, old ones included.
func (v *SessionsView) detailRows() []table.Row {
	if v.selected == nil {
		return nil
	}
	project := v.projectName(v.selected.Path)
	rows := make([]table.Row, 0, len(v.selected.Sessions))
	for _, s := range v.selected.Sessions {
		ctx := "—"
		if s.ContextPct != nil {
			ctx = fmt.Sprintf("%.0f%%", *s.ContextPct)
		}
		rows = append(rows, table.Row{
			sessionMarker(s),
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

// sessionMarker is the one-cell glyph of a session row in the tables: its
// status, else whether it runs. Plain text: the table measures cells
// without reading ANSI.
func sessionMarker(s domain.SessionSummary) string {
	if g := statusGlyph(s.Status); g != "" {
		return g
	}
	if s.Live {
		return liveGlyph
	}
	return idleGlyph
}

// groupMarker is the glyph of a project row: the most urgent status of its
// sessions. Someone waiting for an answer beats work in progress, which
// beats a finished turn.
func groupMarker(g domain.Group) string {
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
