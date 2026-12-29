package tui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/metadata"
)

// The project table and its session tables: Tab from the tree, every
// project and every session of one, old ones included.
func TestProjectSnapshots(t *testing.T) {
	t.Run("projects", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "tab")
		snapshot(t, app, "projects")
	})
	t.Run("project_sessions", func(t *testing.T) {
		app := newTestApp(t)
		press(app, "tab", "j", "enter")
		snapshot(t, app, "project_sessions")
	})
}

// The tables fit the terminal at every width, user groups included.
func TestProjectTablesFit(t *testing.T) {
	for _, w := range []int{160, 120, 100, 80, 60} {
		app := newTestApp(t)
		send(app, tea.WindowSizeMsg{Width: w, Height: 30})
		press(app, "tab")
		groupProject(t, app, "Clients Acme", "acme-api")
		press(app, "g", "enter")
		for _, screen := range []string{"projects", "sessions"} {
			lines := strings.Split(app.View(), "\n")
			if len(lines) > 30 {
				t.Errorf("%s at %d columns: %d lines, want at most 30", screen, w, len(lines))
			}
			for i, l := range lines {
				if n := ansi.StringWidth(l); n > w {
					t.Errorf("%s at %d columns: line %d is %d wide", screen, w, i, n)
				}
			}
			press(app, "j", "enter")
		}
	}
}

func TestProjectViewToggles(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab")
	if v.mode != modeProjects {
		t.Fatalf("tab from the tree: mode = %d, want modeProjects", v.mode)
	}
	if got := v.meta.View(); got != metadata.ViewProjects {
		t.Fatalf("saved view = %q, want %q", got, metadata.ViewProjects)
	}
	if n := len(v.table.Rows()); n != len(v.groups) || n != 2 {
		t.Fatalf("project rows = %d, want every project (2)", n)
	}
	press(app, "tab")
	if v.mode != modeGroups || v.meta.View() != "" {
		t.Fatalf("tab back: mode = %d, saved view = %q", v.mode, v.meta.View())
	}
}

// Enter on a fresh start opens the first project without moving first,
// and the table lists the session the tree keeps in History.
func TestProjectSessions(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab", "j", "enter")
	if v.mode != modeDetail || v.selected == nil || !strings.HasSuffix(v.selected.Path, "acme-api") {
		t.Fatalf("enter on acme-api: mode = %d, selected = %v", v.mode, v.selected)
	}
	if len(v.table.Rows()) != 2 {
		t.Fatalf("session rows = %d, want 2", len(v.table.Rows()))
	}
	press(app, "j")
	if s := v.CursorSession(); s == nil || !strings.HasPrefix(s.ID, "1111") {
		t.Fatalf("cursor session = %v, want the 1111 session", s)
	}
	if g := v.CursorGroup(); g == nil || g.Path != v.selected.Path {
		t.Fatalf("cursor project = %v, want the open project", g)
	}

	press(app, "esc")
	if v.mode != modeProjects {
		t.Fatalf("esc: mode = %d, want modeProjects", v.mode)
	}
	if g := v.tableGroup(); g == nil || !strings.HasSuffix(g.Path, "acme-api") {
		t.Fatalf("cursor after esc = %v, want acme-api", g)
	}

	press(app, "k", "enter")
	if v.selected == nil || !strings.HasSuffix(v.selected.Path, "initech-web") {
		t.Fatalf("enter on the first row: selected = %v", v.selected)
	}
}

// A card or a confirmation opened from a table goes back to that table.
func TestProjectCardsReturn(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab", "j", "enter", "j", "d")
	if v.mode != modeDescribeSession || !strings.HasPrefix(v.describedSession.ID, "1111") {
		t.Fatalf("d on 1111: mode = %d", v.mode)
	}
	press(app, "esc")
	if v.mode != modeDetail {
		t.Fatalf("esc from the card: mode = %d, want modeDetail", v.mode)
	}
	if s := v.CursorSession(); s == nil || !strings.HasPrefix(s.ID, "1111") {
		t.Fatalf("cursor after the card = %v, want 1111", s)
	}

	press(app, "D")
	if v.mode != modeConfirmDelete || v.pendingDelete == nil {
		t.Fatalf("D: mode = %d, want modeConfirmDelete", v.mode)
	}
	press(app, "esc")
	if v.mode != modeDetail {
		t.Fatalf("esc from the confirmation: mode = %d, want modeDetail", v.mode)
	}

	press(app, "esc", "d")
	if v.mode != modeDescribeGroup {
		t.Fatalf("d on a project: mode = %d, want modeDescribeGroup", v.mode)
	}
	press(app, "esc")
	if v.mode != modeProjects {
		t.Fatalf("esc from the project card: mode = %d, want modeProjects", v.mode)
	}

	typeCommand(app, "trash")
	press(app, "esc")
	if v.mode != modeProjects {
		t.Fatalf("esc from the trash: mode = %d, want modeProjects", v.mode)
	}
}

// :projects and :sessions switch from anywhere, the trash included.
func TestProjectCommands(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	typeCommand(app, "trash")
	typeCommand(app, "projects")
	if v.mode != modeProjects || v.meta.View() != metadata.ViewProjects {
		t.Fatalf(":projects: mode = %d, saved view = %q", v.mode, v.meta.View())
	}
	press(app, "enter")
	typeCommand(app, "sessions")
	if v.mode != modeGroups || v.selected != nil || v.meta.View() != "" {
		t.Fatalf(":sessions: mode = %d, selected = %v, saved view = %q", v.mode, v.selected, v.meta.View())
	}
}

// claudio opens on the view used last.
func TestProjectViewOnStart(t *testing.T) {
	app := newTestApp(t)
	press(app, "tab")

	meta, err := metadata.Load()
	if err != nil {
		t.Fatal(err)
	}
	again := New(config.Default(), meta)
	send(again, tea.WindowSizeMsg{Width: 160, Height: 45})
	send(again, loadSessionsCmd(meta.MemberOwners())())
	if again.sessions.mode != modeProjects {
		t.Fatalf("start after tab: mode = %d, want modeProjects", again.sessions.mode)
	}
	if n := len(again.sessions.table.Rows()); n != 2 {
		t.Fatalf("project rows on start = %d, want 2", n)
	}
	press(again, "enter")
	if again.sessions.mode != modeDetail {
		t.Fatalf("enter on start: mode = %d, want modeDetail", again.sessions.mode)
	}
}

// The footer of each table names its keys.
func TestProjectFooters(t *testing.T) {
	app := newTestApp(t)
	press(app, "tab")
	if h := app.sessions.HelpLine(); !strings.Contains(h, "[↵/l] open") || !strings.Contains(h, "[tab] tree") {
		t.Fatalf("project table footer = %q", h)
	}
	press(app, "enter")
	if h := app.sessions.HelpLine(); !strings.Contains(h, "[esc/h] back") || !strings.Contains(h, "[D] delete") {
		t.Fatalf("session table footer = %q", h)
	}
}

// groupProject puts the fixture project whose folder ends in suffix in a
// new user group, as :group create and :group add would.
func groupProject(t *testing.T, app *App, group, suffix string) string {
	t.Helper()
	v := app.sessions
	for _, g := range v.groups {
		if strings.HasSuffix(g.Path, suffix) {
			if !v.meta.HasGroup(group) {
				if err := v.meta.CreateGroup(group); err != nil {
					t.Fatal(err)
				}
			}
			if err := v.meta.AddToGroup(g.Path, group); err != nil {
				t.Fatal(err)
			}
			v.rebuildTable()
			return g.Path
		}
	}
	t.Fatalf("no project ends in %q", suffix)
	return ""
}

// projectRowNames lists the rows of the project table: a user group as
// "[name]", a project as its folder, indented under an open group.
func projectRowNames(v *SessionsView) string {
	var out []string
	for _, r := range v.projectRows {
		switch {
		case r.user != nil:
			out = append(out, "["+r.user.Name+"]")
		case r.indent:
			out = append(out, "  "+filepath.Base(r.group.Path))
		default:
			out = append(out, filepath.Base(r.group.Path))
		}
	}
	return strings.Join(out, ",")
}

// User groups head the project table, folded; Enter opens one and Enter
// on a project inside it lists its sessions.
func TestProjectUserGroups(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab")
	groupProject(t, app, "Clients Acme", "acme-api")
	if got := projectRowNames(v); got != "[Clients Acme],initech-web" {
		t.Fatalf("folded rows = %q", got)
	}
	if g := v.tableGroup(); g == nil || !strings.HasSuffix(g.Path, "initech-web") {
		t.Fatalf("the cursor did not stay on initech-web: %v", g)
	}
	press(app, "g")
	if v.tableUserGroup() == nil {
		t.Fatal("the cursor is not on the group row")
	}
	press(app, "enter")
	if got := projectRowNames(v); got != "[Clients Acme],  acme-api,initech-web" {
		t.Fatalf("open rows = %q", got)
	}
	if ug := v.tableUserGroup(); ug == nil || ug.SessionsTot != 2 {
		t.Fatalf("cursor after opening = %v, want the group with 2 sessions", ug)
	}
	snapshot(t, app, "projects_groups")

	press(app, "j", "enter")
	if v.mode != modeDetail || !strings.HasSuffix(v.selected.Path, "acme-api") {
		t.Fatalf("enter on the grouped project: mode = %d", v.mode)
	}
	press(app, "esc")
	if g := v.tableGroup(); g == nil || !strings.HasSuffix(g.Path, "acme-api") {
		t.Fatalf("cursor after esc = %v, want acme-api inside its group", g)
	}
	press(app, "k", "enter")
	if got := projectRowNames(v); got != "[Clients Acme],initech-web" {
		t.Fatalf("rows after folding = %q", got)
	}
}

// :group create, add, rm and delete, with Tab completing the name.
func TestGroupCommands(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab")
	typeCommand(app, "group create Internal Tools")
	if !v.meta.HasGroup("Internal Tools") {
		t.Fatal(":group create did not create the group")
	}
	// The empty group heads the table; the cursor stays on initech-web.
	initech := v.tableGroup()
	if initech == nil || !strings.HasSuffix(initech.Path, "initech-web") {
		t.Fatalf("cursor = %v, want initech-web", initech)
	}
	press(app, ":")
	for _, r := range "group add In" {
		if r == ' ' {
			press(app, "space")
		} else {
			press(app, string(r))
		}
	}
	press(app, "tab")
	if got := app.command.Value(); got != "group add Internal Tools" {
		t.Fatalf("tab completion = %q", got)
	}
	press(app, "enter")
	if got := v.meta.ProjectGroups(initech.Path); len(got) != 1 || got[0] != "Internal Tools" {
		t.Fatalf("groups of initech-web = %v", got)
	}
	if got := projectRowNames(v); got != "[Internal Tools],acme-api" {
		t.Fatalf("rows = %q", got)
	}
	if v.tableUserGroup() == nil {
		t.Fatal("the cursor did not follow the project into its folded group")
	}

	press(app, "enter", "j")
	typeCommand(app, "group rm Internal Tools")
	if got := v.meta.ProjectGroups(initech.Path); len(got) != 0 {
		t.Fatalf(":group rm left %v", got)
	}

	typeCommand(app, "group delete Internal Tools")
	if v.mode != modeConfirmGroupDelete {
		t.Fatalf(":group delete: mode = %d, want the confirmation", v.mode)
	}
	press(app, "y")
	if v.mode != modeProjects || v.meta.HasGroup("Internal Tools") {
		t.Fatalf("after y: mode = %d, group kept = %v", v.mode, v.meta.HasGroup("Internal Tools"))
	}
}

// A new project started from a user group, or from a project in one,
// joins that group.
func TestNewInheritsUserGroups(t *testing.T) {
	app := newTestApp(t)
	v := app.sessions
	press(app, "tab")
	groupProject(t, app, "Clients", "acme-api")
	press(app, "g")
	if err := v.RequestNew(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(v.newInheritGroups, ","); got != "Clients" {
		t.Fatalf("from the group row: inherit = %q", got)
	}
	press(app, "esc")
	press(app, "enter", "j")
	if err := v.RequestNew(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(v.newInheritGroups, ","); got != "Clients" {
		t.Fatalf("from a grouped project: inherit = %q", got)
	}
}
