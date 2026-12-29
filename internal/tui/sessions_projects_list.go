package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tree"
)

// The project table drawn like the session tree: a user group is a row in
// capitals and in a colour of its own, and its projects carry a bar of
// that colour, so each group reads as one block. The counts sit in
// columns on the right, under a header. The table model (v.table) still
// holds the rows and the cursor; only the drawing is the tree's.

// projectListWide is the inner width from which the list shows turns and
// tokens; below it, only sessions and last activity.
const projectListWide = 90

// renderProjectList draws the project table in the Projects box.
func (v *SessionsView) renderProjectList() string {
	inner := max(v.width-4, 1)
	wide := inner >= projectListWide
	view := v.tableViewportHeight() + 1 // the rows the table drew, plus its header rule

	lines, tops := v.projectListLines(inner, wide)
	cursor := v.table.Cursor()
	if cursor >= 0 && cursor < len(tops) {
		top := tops[cursor]
		if top < v.projOffset {
			v.projOffset = top
		}
		if top >= v.projOffset+view {
			v.projOffset = top - view + 1
		}
	}
	v.projOffset = min(max(v.projOffset, 0), max(len(lines)-view, 0))
	shown := lines[v.projOffset:min(len(lines), v.projOffset+view)]
	for len(shown) < view {
		shown = append(shown, "")
	}

	right := plural(len(v.groups), "project", "projects")
	if len(lines) > view && len(v.projectRows) > 0 {
		right = fmt.Sprintf("↕ %d/%d · ", cursor+1, len(v.projectRows)) + right
	}
	header := " " + spread("", faintStyle.Render("  "+projectCounts("SESSIONS", "TURNS", "TOKENS", "LAST", wide)), inner-1)
	return titledBox(treeTitleStyle.Render("Projects"), faintStyle.Render(right), append([]string{header}, shown...), v.width, true)
}

// projectListLines draws every row at width inner and returns, for each
// row, the line it is on. A blank line closes each open group, and the
// projects in no group come last under a label.
func (v *SessionsView) projectListLines(inner int, wide bool) (lines []string, tops []int) {
	if len(v.projectRows) == 0 {
		return []string{faintStyle.Render("no Claude session yet: :new starts one")}, nil
	}
	tops = make([]int, len(v.projectRows))
	cursor := v.table.Cursor()
	var color string // colour of the group the next rows belong to
	for i, r := range v.projectRows {
		if i > 0 {
			prev := v.projectRows[i-1]
			switch {
			case r.user == nil && !r.indent && (prev.user != nil || prev.indent):
				// The projects in no group, under a label of their own.
				lines = append(lines, "", "   "+sectionStyle.Render("Other projects"))
			case r.user != nil && prev.indent:
				lines = append(lines, "") // the end of an open group
			}
		}
		var left, right string
		switch {
		case r.user != nil:
			ug := r.user
			color = clients.PaletteColor(ug.Name)
			fold := foldShut + " "
			if v.expandedGroups[ug.Name] {
				fold = foldOpen + " "
			}
			left = fold + lipgloss.NewStyle().Bold(true).Render(colorName(strings.ToUpper(ug.Name), color)) +
				faintStyle.Render(" · "+plural(len(ug.Members), "project", "projects"))
			right = rankGlyph(userGroupRank(ug)) + " " + lipgloss.NewStyle().Bold(true).Render(projectCounts(
				sessionCount(ug.LiveSessions, ug.SessionsTot), fmt.Sprint(ug.TurnsTot), humanInt(ug.TokensTot), ageOrDash(ug.LastActivity), wide))
		default:
			g := r.group
			name, pcolor := v.projectNameColor(g.Path)
			prefix := "  "
			if r.indent {
				prefix = "  " + colorName(cardBar, color) + " "
			}
			left = prefix + lipgloss.NewStyle().Bold(true).Render(colorName(name, pcolor)) +
				"  " + faintStyle.Render(pathutil.Display(g.Path))
			right = rankGlyph(projectRank(*g)) + " " + projectCounts(sessionCount(g.LiveSessions, len(g.Sessions)),
				fmt.Sprint(g.TotalTurns), humanInt(g.TotalTokens), ageOrDash(g.LastActivity), wide)
		}
		tops[i] = len(lines)
		line := spread(left, right, inner-1)
		if i == cursor && v.mode == modeProjects {
			lines = append(lines, treeSelStyle.Render(cursorMark+ansi.Strip(line)))
		} else {
			lines = append(lines, " "+line)
		}
	}
	return lines, tops
}

// projectCounts lays out the count columns: sessions, turns, tokens and
// last activity; without turns and tokens when narrow. The status glyph
// goes before them, in a column of its own.
func projectCounts(sessions, turns, tokens, last string, wide bool) string {
	if !wide {
		return fmt.Sprintf("%8s  %4s", sessions, last)
	}
	return fmt.Sprintf("%8s  %6s  %7s  %4s", sessions, turns, tokens, last)
}

// projectRank is the most urgent status among the sessions of a project.
func projectRank(g domain.Group) int {
	rank := tree.RankClosed
	for _, s := range g.Sessions {
		rank = min(rank, tree.RankOf(s))
	}
	return rank
}

// userGroupRank is the most urgent status among the projects of a group.
func userGroupRank(ug *userGroupAgg) int {
	rank := tree.RankClosed
	for _, g := range ug.Members {
		rank = min(rank, projectRank(*g))
	}
	return rank
}
