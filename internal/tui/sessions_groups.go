package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/tui/table"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

// rowKind discriminates entries in the groups-view display list.
type rowKind int

// userGroupAgg holds the totals aggregated across the auto-groups that
// belong to a user-defined supergroup.
type userGroupAgg struct {
	Name         string
	Members      []*domain.Group
	SessionsTot  int
	LiveSessions int
	TurnsTot     int
	TokensTot    int
	LastActivity time.Time
}

// displayRow is a single line in the groups view: either an auto-detected
// project group or a user-defined supergroup container. Auto-groups that
// belong to at least one user-group are rendered indented beneath each of
// their containers and don't appear at the top level.
type displayRow struct {
	kind      rowKind
	autoGroup *domain.Group
	userGroup *userGroupAgg
	indent    bool
}

// CursorGroup returns the group currently under the cursor in groups mode,
// or nil if the cursor isn't on a group row. With the focus in the
// activity panel it is the project of the card under the panel's cursor.
func (v *SessionsView) CursorGroup() *domain.Group {
	if v.mode != modeGroups {
		return nil
	}
	if v.activityFocus {
		if it := v.activityCursor(); it != nil {
			return findGroup(v.groups, it.project.Path)
		}
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.displayRows) {
		return nil
	}
	dr := v.displayRows[idx]
	if dr.kind != rowAutoGroup {
		return nil
	}
	return dr.autoGroup
}

// CursorUserGroup returns the user-group at the cursor (or nil).
func (v *SessionsView) CursorUserGroup() *userGroupAgg {
	if v.mode != modeGroups {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.displayRows) {
		return nil
	}
	dr := v.displayRows[idx]
	if dr.kind != rowUserGroup {
		return nil
	}
	return dr.userGroup
}

// GroupNames exposes user-group names for `:group <verb> <name>` autocomplete.
func (v *SessionsView) GroupNames() []string {
	if v.meta == nil {
		return nil
	}
	return v.meta.GroupNames()
}

// CreateUserGroup forwards to metadata + emits a feedback toast.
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

// AddCursorToGroup adds the auto-group under the cursor to the named user-group.
func (v *SessionsView) AddCursorToGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group add needs an auto-group row under the cursor")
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

// RequestGroupDelete validates the named group and opens the confirm modal.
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

func (v *SessionsView) RenameGroup(path, name string) error {
	if v.meta == nil {
		return nil
	}
	if err := v.meta.SetName(path, name); err != nil {
		return err
	}
	v.rebuildTable()
	return nil
}

func (v *SessionsView) renderGroupCard() string {
	g := v.describedGroup
	if g == nil {
		return "(no group selected)"
	}
	auto := pathutil.FriendlyName(g.Path)
	displayName := auto
	hasOverride := false
	if v.meta != nil {
		displayName = v.meta.DisplayName(g.Path, auto)
		hasOverride = v.meta.HasOverride(g.Path)
	}
	rows := []string{
		cardTitle.Render("Project"),
		labelLine("Name:", displayName),
	}
	if hasOverride {
		rows = append(rows, labelLine("Auto Name:", auto))
	}
	rows = append(rows,
		labelLine("Working Dir:", g.Path),
		labelLine("Sessions:", fmt.Sprintf("%d", len(g.Sessions))),
		labelLine("Live Sessions:", fmt.Sprintf("%d", g.LiveSessions)),
		labelLine("Total Turns:", fmt.Sprintf("%d", g.TotalTurns)),
		labelLine("Total Tokens:", fmt.Sprintf("%d (%s)", g.TotalTokens, humanInt(g.TotalTokens))),
		labelLine("Last Activity:", fmt.Sprintf("%s (%s ago)",
			g.LastActivity.Format("2006-01-02 15:04:05"),
			humanAge(timeNow().Sub(g.LastActivity)))),
	)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmGroupDeleteCard() string {
	name := v.pendingGroupDelete
	if name == "" {
		return "(no group selected)"
	}
	if v.meta == nil {
		return "(no metadata store)"
	}
	memberPaths := v.meta.ProjectsInGroup(name)
	rows := []string{
		cardWarn.Render("Confirm group delete"),
		labelLine("Group:", name),
		labelLine("Members:", fmt.Sprintf("%d projects", len(memberPaths))),
	}
	if len(memberPaths) > 0 {
		maxName := 0
		for _, p := range memberPaths {
			fn := pathutil.FriendlyName(p)
			if len(fn) > maxName {
				maxName = len(fn)
			}
		}
		rows = append(rows, "", cardValue.Render("After delete:"))
		for _, p := range memberPaths {
			friendly := pathutil.FriendlyName(p)
			var remaining []string
			for _, g := range v.meta.ProjectGroups(p) {
				if g != name {
					remaining = append(remaining, g)
				}
			}
			var dest string
			if len(remaining) == 0 {
				dest = "→ root"
			} else {
				dest = "→ " + strings.Join(remaining, ", ")
			}
			rows = append(rows, cardValue.Render(fmt.Sprintf("  • %-*s  %s", maxName, friendly, dest)))
		}
	}
	rows = append(rows,
		"",
		cardValue.Render("The user-group definition will be removed."),
		cardValue.Render("Projects on disk and their transcripts are untouched."),
	)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

// groupColumns returns the column layout for the :sessions / groups view.
// PROJECT and WORKING DIR are flexible; numeric columns stay fixed.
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

// buildDisplayRows assembles the groups-view list combining user-groups
// (with their member auto-groups indented underneath) and any auto-groups
// not in any user-group at the top level.
func (v *SessionsView) buildDisplayRows() []displayRow {
	if v.meta == nil {
		out := make([]displayRow, 0, len(v.groups))
		for i := range v.groups {
			out = append(out, displayRow{kind: rowAutoGroup, autoGroup: &v.groups[i]})
		}
		return out
	}

	pathToGroup := make(map[string]*domain.Group, len(v.groups))
	for i := range v.groups {
		pathToGroup[v.groups[i].Path] = &v.groups[i]
	}

	inUserGroup := make(map[string]bool)
	userGroupNames := v.meta.GroupNames()

	// Sort user-groups by LastActivity (newest first); empty groups go to bottom.
	type ugWithSort struct {
		name string
		agg  *userGroupAgg
	}
	var ugs []ugWithSort
	for _, name := range userGroupNames {
		var members []*domain.Group
		for _, path := range v.meta.ProjectsInGroup(name) {
			g, ok := pathToGroup[path]
			if !ok {
				continue // member exists in metadata but has no sessions yet
			}
			members = append(members, g)
			inUserGroup[path] = true
		}
		sort.Slice(members, func(i, j int) bool {
			return members[i].LastActivity.After(members[j].LastActivity)
		})
		agg := &userGroupAgg{Name: name, Members: members}
		for _, m := range members {
			agg.SessionsTot += len(m.Sessions)
			agg.LiveSessions += m.LiveSessions
			agg.TurnsTot += m.TotalTurns
			agg.TokensTot += m.TotalTokens
			if m.LastActivity.After(agg.LastActivity) {
				agg.LastActivity = m.LastActivity
			}
		}
		ugs = append(ugs, ugWithSort{name: name, agg: agg})
	}
	sort.SliceStable(ugs, func(i, j int) bool {
		ai := ugs[i].agg.LastActivity
		aj := ugs[j].agg.LastActivity
		if ai.IsZero() != aj.IsZero() {
			return !ai.IsZero()
		}
		return ai.After(aj)
	})

	var out []displayRow
	for _, u := range ugs {
		out = append(out, displayRow{kind: rowUserGroup, userGroup: u.agg})
		// Default state: collapsed. Members only render when the group has
		// been explicitly expanded by the user (Enter on the user-group row).
		if !v.expandedGroups[u.agg.Name] {
			continue
		}
		for _, m := range u.agg.Members {
			out = append(out, displayRow{kind: rowAutoGroup, autoGroup: m, indent: true})
		}
	}
	for i := range v.groups {
		if inUserGroup[v.groups[i].Path] {
			continue
		}
		out = append(out, displayRow{kind: rowAutoGroup, autoGroup: &v.groups[i]})
	}
	return out
}

func (v *SessionsView) groupRows() []table.Row {
	v.displayRows = v.buildDisplayRows()
	rows := make([]table.Row, 0, len(v.displayRows))
	for _, dr := range v.displayRows {
		switch dr.kind {
		case rowUserGroup:
			ug := dr.userGroup
			marker := "▶"
			projects := fmt.Sprintf("(%d projects, collapsed)", len(ug.Members))
			if v.expandedGroups[ug.Name] {
				marker = "▼"
				projects = fmt.Sprintf("(%d projects)", len(ug.Members))
			}
			sessions := fmt.Sprintf("%d", ug.SessionsTot)
			if ug.LiveSessions > 0 {
				sessions = fmt.Sprintf("%d/%d", ug.LiveSessions, ug.SessionsTot)
			}
			rows = append(rows, table.Row{
				marker,
				truncate(ug.Name, 21),
				truncate(projects, 39),
				sessions,
				fmt.Sprintf("%d", ug.TurnsTot),
				humanInt(ug.TokensTot),
				ageOrDash(ug.LastActivity),
			})
		case rowAutoGroup:
			g := dr.autoGroup
			indent := ""
			if dr.indent {
				indent = "  "
			}
			marker := groupMarker(*g)
			sessions := fmt.Sprintf("%d", len(g.Sessions))
			if g.LiveSessions > 0 {
				sessions = fmt.Sprintf("%d/%d", g.LiveSessions, len(g.Sessions))
			}
			name := pathutil.FriendlyName(g.Path)
			if v.meta != nil {
				name = v.meta.DisplayName(g.Path, name)
			}
			rows = append(rows, table.Row{
				indent + marker,
				indent + colorName(truncate(name, 21-len(indent)), v.colorOf(g.Path, name).Background),
				truncate(indent+pathutil.Display(g.Path), 39),
				indent + sessions,
				indent + fmt.Sprintf("%d", g.TotalTurns),
				indent + humanInt(g.TotalTokens),
				indent + humanAge(timeNow().Sub(g.LastActivity)),
			})
		}
	}
	return rows
}
