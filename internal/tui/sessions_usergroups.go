package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

// User groups: labels of the user's own ("Clients", "Internal") that
// gather projects in the project table, folded until Enter opens them.
// They live in projects.toml ([groups] and each project's groups) and are
// managed with :group.

// userGroupAgg holds the totals of the projects of a user group.
type userGroupAgg struct {
	Name         string
	Members      []*domain.Group
	SessionsTot  int
	LiveSessions int
	TurnsTot     int
	TokensTot    int
	LastActivity time.Time
}

// projectRow is one row of the project table: a user group, or a project
// at the top level or indented under its open group.
type projectRow struct {
	group  *domain.Group
	user   *userGroupAgg
	indent bool
}

// buildProjectRows lists the user groups, most recent first and empty
// ones last, each followed by its projects when open, then the projects
// in no group.
func (v *SessionsView) buildProjectRows() []projectRow {
	if v.meta == nil {
		out := make([]projectRow, 0, len(v.groups))
		for i := range v.groups {
			out = append(out, projectRow{group: &v.groups[i]})
		}
		return out
	}
	byPath := make(map[string]*domain.Group, len(v.groups))
	for i := range v.groups {
		byPath[v.groups[i].Path] = &v.groups[i]
	}
	grouped := map[string]bool{}
	var aggs []*userGroupAgg
	for _, name := range v.meta.GroupNames() {
		agg := &userGroupAgg{Name: name}
		for _, path := range v.meta.ProjectsInGroup(name) {
			g, ok := byPath[path]
			if !ok {
				continue // a member with no session yet
			}
			agg.Members = append(agg.Members, g)
			grouped[path] = true
		}
		sort.Slice(agg.Members, func(i, j int) bool {
			return agg.Members[i].LastActivity.After(agg.Members[j].LastActivity)
		})
		for _, m := range agg.Members {
			agg.SessionsTot += len(m.Sessions)
			agg.LiveSessions += m.LiveSessions
			agg.TurnsTot += m.TotalTurns
			agg.TokensTot += m.TotalTokens
			if m.LastActivity.After(agg.LastActivity) {
				agg.LastActivity = m.LastActivity
			}
		}
		aggs = append(aggs, agg)
	}
	sort.SliceStable(aggs, func(i, j int) bool {
		a, b := aggs[i].LastActivity, aggs[j].LastActivity
		if a.IsZero() != b.IsZero() {
			return !a.IsZero()
		}
		return a.After(b)
	})

	var out []projectRow
	for _, agg := range aggs {
		out = append(out, projectRow{user: agg})
		if !v.expandedGroups[agg.Name] {
			continue
		}
		for _, m := range agg.Members {
			out = append(out, projectRow{group: m, indent: true})
		}
	}
	for i := range v.groups {
		if !grouped[v.groups[i].Path] {
			out = append(out, projectRow{group: &v.groups[i]})
		}
	}
	return out
}

// tableUserGroup is the user group under the cursor of the project table.
func (v *SessionsView) tableUserGroup() *userGroupAgg {
	i := v.table.Cursor()
	if v.mode != modeProjects || i < 0 || i >= len(v.projectRows) {
		return nil
	}
	return v.projectRows[i].user
}

// toggleUserGroup opens or folds the user group under the cursor.
func (v *SessionsView) toggleUserGroup(ug *userGroupAgg) {
	if v.expandedGroups == nil {
		v.expandedGroups = map[string]bool{}
	}
	v.expandedGroups[ug.Name] = !v.expandedGroups[ug.Name]
	v.rebuildTable()
}

// GroupNames exposes user-group names for `:group <verb> <name>` completion.
func (v *SessionsView) GroupNames() []string {
	if v.meta == nil {
		return nil
	}
	return v.meta.GroupNames()
}

// CreateUserGroup is :group create.
func (v *SessionsView) CreateUserGroup(name string) {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.CreateGroup(name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("created group " + name)
	v.rebuildTable()
}

// AddCursorToGroup is :group add: the project under the cursor joins the
// named user group.
func (v *SessionsView) AddCursorToGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group add needs a project under the cursor")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.AddToGroup(g.Path, name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("added " + pathutil.FriendlyName(g.Path) + " → " + name)
	v.rebuildTable()
}

// RemoveCursorFromGroup is :group rm, the inverse of AddCursorToGroup.
func (v *SessionsView) RemoveCursorFromGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group rm needs a project under the cursor")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.RemoveFromGroup(g.Path, name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("removed " + pathutil.FriendlyName(g.Path) + " from " + name)
	v.rebuildTable()
}

// RequestGroupDelete is :group delete: it asks before deleting.
func (v *SessionsView) RequestGroupDelete(name string) {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if !v.meta.HasGroup(name) {
		v.Warn("group does not exist: " + name)
		return
	}
	v.pendingGroupDelete = name
	v.mode = modeConfirmGroupDelete
}

// deleteGroup deletes the group the confirmation was about.
func (v *SessionsView) deleteGroup() {
	name := v.pendingGroupDelete
	v.pendingGroupDelete = ""
	if name != "" && v.meta != nil {
		if err := v.meta.DeleteGroup(name); err != nil {
			v.Error("group delete failed: " + err.Error())
		} else {
			v.Info("deleted group " + name)
		}
	}
	if v.cursorUserGroup == name {
		v.cursorUserGroup = ""
	}
	v.backToList()
}

func (v *SessionsView) renderConfirmGroupDeleteCard() string {
	name := v.pendingGroupDelete
	if name == "" || v.meta == nil {
		return "(no group selected)"
	}
	members := v.meta.ProjectsInGroup(name)
	rows := []string{
		cardWarn.Render("Confirm group delete"),
		labelLine("Group:", name),
		labelLine("Members:", fmt.Sprintf("%d projects", len(members))),
	}
	if len(members) > 0 {
		width := 0
		for _, p := range members {
			width = max(width, len(pathutil.FriendlyName(p)))
		}
		rows = append(rows, "", cardValue.Render("After delete:"))
		for _, p := range members {
			var rest []string
			for _, g := range v.meta.ProjectGroups(p) {
				if g != name {
					rest = append(rest, g)
				}
			}
			dest := "→ top level"
			if len(rest) > 0 {
				dest = "→ " + strings.Join(rest, ", ")
			}
			rows = append(rows, cardValue.Render(fmt.Sprintf("  • %-*s  %s", width, pathutil.FriendlyName(p), dest)))
		}
	}
	rows = append(rows,
		"",
		cardValue.Render("The user-group definition will be removed."),
		cardValue.Render("Projects on disk and their transcripts are untouched."),
	)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

// shortestMemberPath returns the member path of a user group with the
// fewest path components, ties in alphabetic order; "" without members.
func shortestMemberPath(ug *userGroupAgg) string {
	if ug == nil || len(ug.Members) == 0 {
		return ""
	}
	best := ug.Members[0].Path
	for _, m := range ug.Members[1:] {
		c, b := strings.Count(m.Path, "/"), strings.Count(best, "/")
		if c < b || c == b && m.Path < best {
			best = m.Path
		}
	}
	return best
}
