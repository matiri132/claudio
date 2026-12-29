package wm

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

type call []string

// fakeEnv answers like a desktop: vars, installed tools, and a reply per
// command. Every command is recorded.
func fakeEnv(vars map[string]string, tools []string, reply func(c call) (string, error)) (Env, *[]call) {
	var calls []call
	return Env{
		Getenv: func(k string) string { return vars[k] },
		LookPath: func(tool string) (string, error) {
			for _, t := range tools {
				if t == tool {
					return "/usr/bin/" + tool, nil
				}
			}
			return "", exec.ErrNotFound
		},
		Run: func(name string, args ...string) (string, error) {
			c := append(call{name}, args...)
			calls = append(calls, c)
			return reply(c)
		},
	}, &calls
}

const sid = "1a2b3c4d-0000-4000-8000-000000000000"

func TestForSession(t *testing.T) {
	w := ForSession(" 1A2B3C4D-0000-4000-8000-000000000000 ")
	if w.Role != "claudio-1a2b3c4d-0000-4000-8000-000000000000" || w.Marker != "[1a2b3c4d]" {
		t.Errorf("ForSession = %+v", w)
	}
	if ForSession("") != (WindowID{}) {
		t.Error("empty id must give an empty identity")
	}
	if got := ParseWindowArg("claudio-anything"); got.Role != "claudio-anything" || got.Marker != "" {
		t.Errorf("role argument: %+v", got)
	}
	if got := ParseWindowArg(sid); got != ForSession(sid) {
		t.Errorf("session argument: %+v", got)
	}
}

func TestDetect(t *testing.T) {
	cases := []struct {
		vars  map[string]string
		tools []string
		name  string
		caps  []string
	}{
		{map[string]string{"XDG_CURRENT_DESKTOP": "i3", "DISPLAY": ":0"}, []string{"i3-msg", "xdotool"}, "i3", []string{"focus", "layouts", "headers", "workspaces", "window list", "close"}},
		{map[string]string{"I3SOCK": "/run/i3"}, []string{"i3-msg"}, "i3", []string{"focus", "layouts", "headers", "workspaces", "window list", "close"}},
		{map[string]string{"SWAYSOCK": "/run/sway"}, []string{"swaymsg"}, "sway", []string{"focus", "headers", "workspaces", "close"}},
		{map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, []string{"hyprctl"}, "Hyprland", []string{"focus"}},
		{map[string]string{"DISPLAY": ":0", "XDG_CURRENT_DESKTOP": "XFCE"}, []string{"xdotool"}, "X11 (xdotool)", []string{"focus"}},
		// GNOME on Wayland: nothing we can drive.
		{map[string]string{"XDG_CURRENT_DESKTOP": "GNOME", "WAYLAND_DISPLAY": "wayland-0"}, []string{"xdotool"}, "none", nil},
		// i3 session whose tool is missing falls through to xdotool.
		{map[string]string{"XDG_CURRENT_DESKTOP": "i3", "DISPLAY": ":0"}, []string{"xdotool"}, "X11 (xdotool)", []string{"focus"}},
	}
	for _, c := range cases {
		env, _ := fakeEnv(c.vars, c.tools, func(call) (string, error) { return "", nil })
		m := Detect(env)
		if m.Name() != c.name || !reflect.DeepEqual(Capabilities(m), c.caps) {
			t.Errorf("Detect(%v, %v) = %s %v, want %s %v", c.vars, c.tools, m.Name(), Capabilities(m), c.name, c.caps)
		}
	}
	env, _ := fakeEnv(nil, nil, func(call) (string, error) { return "", nil })
	if err := Detect(env).Focus(ForSession(sid)); !errors.Is(err, ErrUnsupported) {
		t.Errorf("none.Focus = %v", err)
	}
}

const (
	ok   = `[{"success":true}]`
	fail = "ERROR: No window matches given criteria\n" + `[{"success":false,"error":"No window matches given criteria"}]`
)

func i3Env(reply func(c call) (string, error)) (Env, *[]call) {
	return fakeEnv(map[string]string{"XDG_CURRENT_DESKTOP": "i3"}, []string{"i3-msg"}, reply)
}

func TestI3FocusPrefersRole(t *testing.T) {
	env, calls := i3Env(func(call) (string, error) { return ok, nil })
	if err := Detect(env).Focus(ForSession(sid)); err != nil {
		t.Fatal(err)
	}
	want := []call{{"i3-msg", `[window_role="^claudio-1a2b3c4d-0000-4000-8000-000000000000$"] focus`}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls = %q, want %q", *calls, want)
	}
}

// A window opened by an emulator that cannot set a role is still found by
// its title marker.
func TestI3FocusFallsBackToTitle(t *testing.T) {
	env, calls := i3Env(func(c call) (string, error) {
		if strings.Contains(c[1], "window_role") {
			return fail, nil
		}
		return ok, nil
	})
	if err := Detect(env).Focus(ForSession(sid)); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || (*calls)[1][1] != `[title="\\[1a2b3c4d\\]"] focus` {
		t.Errorf("calls = %q", *calls)
	}

	env, _ = i3Env(func(call) (string, error) { return fail, nil })
	if err := Detect(env).Focus(ForSession(sid)); !errors.Is(err, ErrNotFound) {
		t.Errorf("no window: err = %v", err)
	}
}

func TestSwayFocusUsesTitleOnly(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"SWAYSOCK": "/run/sway"}, []string{"swaymsg"}, func(call) (string, error) {
		return `[ { "success": true } ]`, nil
	})
	if err := Detect(env).Focus(ForSession(sid)); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || strings.Contains((*calls)[0][1], "window_role") {
		t.Errorf("sway must not match by role: %q", *calls)
	}
}

func TestHyprlandAndX11Focus(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, []string{"hyprctl"}, func(call) (string, error) { return "ok", nil })
	if err := Detect(env).Focus(ForSession(sid)); err != nil || !reflect.DeepEqual((*calls)[0], call{"hyprctl", "dispatch", "focuswindow", `title:\[1a2b3c4d\]`}) {
		t.Errorf("hyprland: %v %q", err, *calls)
	}

	env, calls = fakeEnv(map[string]string{"DISPLAY": ":0"}, []string{"xdotool"}, func(c call) (string, error) {
		if c[1] == "search" {
			return "111\n222\n", nil
		}
		return "", nil
	})
	if err := Detect(env).Focus(ForSession(sid)); err != nil {
		t.Fatal(err)
	}
	want := []call{{"xdotool", "search", "--name", `\[1a2b3c4d\]`}, {"xdotool", "windowactivate", "222"}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("x11 calls = %q", *calls)
	}
	// A role alone (no marker) cannot be matched by title-only managers.
	if err := Detect(env).Focus(WindowID{Role: "claudio-x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("x11 with role only: %v", err)
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var fixtureWindows = []WindowID{
	{Role: "claudio-aaaaaaaa-0000-4000-8000-000000000001"},
	{Role: "claudio-bbbbbbbb-0000-4000-8000-000000000002"},
	{Role: "claudio-cccccccc-0000-4000-8000-000000000003"},
	{Role: "claudio-dddddddd-0000-4000-8000-000000000004"},
	{Role: "claudio-ffffffff-0000-4000-8000-000000000005"}, // floating: not in any layout
	{Role: "claudio-99999999-0000-4000-8000-000000000009"}, // not open
	{Marker: "[12345678]"},                                 // no role: cannot be placed
}

func TestI3Snapshot(t *testing.T) {
	env, _ := i3Env(func(c call) (string, error) {
		if reflect.DeepEqual(c, call{"i3-msg", "-t", "get_tree"}) {
			return fixture(t, "i3-tree.json"), nil
		}
		return "", errors.New("unexpected")
	})
	lm := Detect(env).(LayoutManager)
	layouts, err := lm.Snapshot(fixtureWindows)
	if err != nil {
		t.Fatal(err)
	}
	// Workspace 4: a | (b / c). Workspace "7 docs": d alone; the browser,
	// the file manager and the tab container that held d are not claudio's.
	testkit.GoldenJSON(t, "snapshot.golden.json", layouts)
	if len(layouts) != 2 || !reflect.DeepEqual(layouts[0].Windows(), []string{
		"claudio-aaaaaaaa-0000-4000-8000-000000000001",
		"claudio-bbbbbbbb-0000-4000-8000-000000000002",
		"claudio-cccccccc-0000-4000-8000-000000000003",
	}) {
		t.Errorf("layouts = %+v", layouts)
	}
	if got, _ := lm.Snapshot(nil); got != nil {
		t.Errorf("no windows asked: %v", got)
	}
}

func TestI3Restore(t *testing.T) {
	testkit.Home(t)
	var layoutFile, layoutJSON string
	env, calls := i3Env(func(c call) (string, error) {
		switch {
		case reflect.DeepEqual(c, call{"i3-msg", "-t", "get_tree"}):
			return fixture(t, "i3-tree.json"), nil
		case reflect.DeepEqual(c, call{"i3-msg", "-t", "get_workspaces"}):
			return fixture(t, "i3-workspaces.json"), nil
		case strings.HasPrefix(c[1], "append_layout "):
			layoutFile = strings.Trim(strings.TrimPrefix(c[1], "append_layout "), `"`)
			b, err := os.ReadFile(layoutFile)
			if err != nil {
				return fail, nil
			}
			layoutJSON = string(b)
		}
		return ok, nil
	})
	lm := Detect(env).(LayoutManager)
	layouts, _ := lm.Snapshot(fixtureWindows)

	ws, err := lm.Restore(layouts[0], "board")
	if err != nil {
		t.Fatal(err)
	}
	// Workspaces 2 and 4 exist: the lowest free number is used.
	if ws != "1: board" {
		t.Errorf("workspace = %q, want 1: board", ws)
	}
	n := len(*calls)
	if (*calls)[n-2][1] != `workspace "1: board"` || !strings.HasPrefix((*calls)[n-1][1], "append_layout ") {
		t.Errorf("commands = %q", (*calls)[n-2:])
	}
	if !strings.HasPrefix(layoutFile, layoutDir()) {
		t.Errorf("layout file %q is not under %q, where i3 can read it", layoutFile, layoutDir())
	}
	if _, err := os.Stat(layoutFile); !os.IsNotExist(err) {
		t.Error("layout file left behind")
	}
	testkit.Golden(t, "append_layout.golden.json", []byte(layoutJSON+"\n"))

	// An empty name keeps the label of the saved workspace, not its number.
	if ws, _ := lm.Restore(layouts[1], ""); ws != "1: docs" {
		t.Errorf("empty name: workspace = %q", ws)
	}
	if _, err := lm.Restore(Layout{Workspace: "x"}, "x"); err == nil {
		t.Error("a layout without windows must be refused")
	}
}

func TestI3RestoreFailures(t *testing.T) {
	testkit.Home(t)
	l := Layout{Workspace: "w", Root: Node{Split: "h", Percent: 1, Children: []Node{{Window: "claudio-a", Percent: 1}}}}
	env, _ := i3Env(func(c call) (string, error) {
		if c[1] == "-t" {
			return "[]", nil
		}
		if strings.HasPrefix(c[1], "append_layout") {
			return fail, nil
		}
		return ok, nil
	})
	if _, err := Detect(env).(LayoutManager).Restore(l, "w"); err == nil || !strings.Contains(err.Error(), "rejected the layout") {
		t.Errorf("rejected layout: %v", err)
	}
}

func TestI3NewWorkspaceSkipsUsedNumbersAndNames(t *testing.T) {
	testkit.Home(t)
	env, calls := i3Env(func(c call) (string, error) {
		if reflect.DeepEqual(c, call{"i3-msg", "-t", "get_workspaces"}) {
			return `[{"num":1,"name":"1"},{"num":2,"name":"2: mail"},{"num":-1,"name":"3: acme"}]`, nil
		}
		return ok, nil
	})
	l := Layout{Workspace: "4: acme", Root: Node{Split: "h", Percent: 1, Children: []Node{{Window: "claudio-a", Percent: 1}}}}
	ws, err := Detect(env).(LayoutManager).Restore(l, `ac"me`)
	if err != nil {
		t.Fatal(err)
	}
	// 1 and 2 are taken by number, "3: acme" by name; the quote is dropped.
	if ws != "4: acme" {
		t.Errorf("workspace = %q, want 4: acme (calls %q)", ws, *calls)
	}
}

func TestWorkspaceLabel(t *testing.T) {
	for in, want := range map[string]string{
		"4": "", "4: docs": "docs", "7 docs": "docs", "docs": "docs", " 12:  web ": "web", "": "",
	} {
		if got := workspaceLabel(in); got != want {
			t.Errorf("workspaceLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// The focused window says which session the user looks at: on i3 by its
// role, on sway by the marker at the end of its title.
func TestFocused(t *testing.T) {
	const id = "aaaaaaaa-0000-4000-8000-000000000001"
	tree := func(focused string) string {
		return `{"type":"root","nodes":[{"type":"workspace","name":"3","nodes":[
			{"type":"con","window":1,"focused":` + strconv.FormatBool(focused == "a") + `,"name":"acme-api · nightly ETL [aaaaaaaa]","window_properties":{"window_role":"claudio-` + id + `"}},
			{"type":"con","app_id":"foot","focused":` + strconv.FormatBool(focused == "w") + `,"name":"acme-api · nightly ETL [aaaaaaaa]"},
			{"type":"con","window":2,"focused":` + strconv.FormatBool(focused == "b") + `,"name":"Mozilla Firefox","window_properties":{"window_role":"browser"}}]}]}`
	}
	i3 := func(reply string) Env {
		env, _ := i3Env(func(call) (string, error) { return reply, nil })
		return env
	}
	sway := func(reply string) Env {
		env, _ := fakeEnv(map[string]string{"SWAYSOCK": "/run/sway"}, []string{"swaymsg"}, func(call) (string, error) { return reply, nil })
		return env
	}
	for _, c := range []struct {
		name    string
		env     Env
		want    WindowID
		matches bool
	}{
		{"i3 role", i3(tree("a")), WindowID{Role: "claudio-" + id, Marker: "[aaaaaaaa]"}, true},
		{"i3 other window", i3(tree("b")), WindowID{}, false},
		{"i3 no focus", i3(tree("")), WindowID{}, false},
		{"sway title", sway(tree("a")), WindowID{Marker: "[aaaaaaaa]"}, true},
		{"sway wayland window", sway(tree("w")), WindowID{Marker: "[aaaaaaaa]"}, true},
	} {
		got, err := Detect(c.env).(FocusReporter).Focused()
		if err != nil || got != c.want {
			t.Errorf("%s: Focused = %+v, %v; want %+v", c.name, got, err, c.want)
		}
		if got.Is(id) != c.matches || got.Is("bbbbbbbb-0000-4000-8000-000000000002") {
			t.Errorf("%s: Is(%s) = %v, want %v", c.name, id, got.Is(id), c.matches)
		}
	}
}

func TestMarkerIn(t *testing.T) {
	for title, want := range map[string]string{
		"acme-api · nightly ETL [1a2b3c4d]": "[1a2b3c4d]",
		"acme-api [1a2b3c4d]  ":             "[1a2b3c4d]",
		"notes [draft] for later":           "",
		"Mozilla Firefox":                   "",
		"[x-y]":                             "",
	} {
		if got := MarkerIn(title); got != want {
			t.Errorf("MarkerIn(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestI3Windows(t *testing.T) {
	env, _ := i3Env(func(c call) (string, error) {
		if reflect.DeepEqual(c, call{"i3-msg", "-t", "get_tree"}) {
			return fixture(t, "i3-tree.json"), nil
		}
		return "", errors.New("unexpected")
	})
	got, err := Detect(env).(WindowLister).Windows()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, p := range got {
		lines = append(lines, p.SessionID()+" @ "+p.Workspace+map[bool]string{true: " (floating)"}[p.Floating])
	}
	testkit.GoldenJSON(t, "windows.golden.json", lines)
	if len(got) == 0 || got[0].SessionID() != "aaaaaaaa-0000-4000-8000-000000000001" || got[0].Workspace != "4" {
		t.Errorf("first window = %+v", got)
	}
	if (Placement{Window: WindowID{Role: "browser"}}).SessionID() != "" {
		t.Error("a window without a claudio role has no session")
	}
}

func TestClose(t *testing.T) {
	env, calls := i3Env(func(call) (string, error) { return ok, nil })
	if err := Detect(env).(Closer).Close(ForSession(sid)); err != nil {
		t.Fatal(err)
	}
	want := `[window_role="^claudio-1a2b3c4d-0000-4000-8000-000000000000$"] kill`
	if got := (*calls)[0][1]; got != want {
		t.Errorf("command = %s\nwant      %s", got, want)
	}
	env, _ = i3Env(func(call) (string, error) { return fail, nil })
	if err := Detect(env).(Closer).Close(ForSession(sid)); !errors.Is(err, ErrNotFound) {
		t.Errorf("no window: %v", err)
	}
}

func TestLayoutOnly(t *testing.T) {
	l := Layout{Workspace: "4", Root: Node{Split: "h", Percent: 1, Children: []Node{
		{Window: "a", Percent: 0.3},
		{Split: "v", Percent: 0.7, Children: []Node{{Window: "b", Percent: 0.25}, {Window: "c", Percent: 0.75}}},
	}}}
	keep := func(roles ...string) func(string) bool {
		return func(r string) bool {
			for _, k := range roles {
				if k == r {
					return true
				}
			}
			return false
		}
	}
	// Dropping b leaves the right column with c alone: c takes its share.
	got, ok := l.Only(keep("a", "c"))
	want := Layout{Workspace: "4", Root: Node{Split: "h", Percent: 1, Children: []Node{
		{Window: "a", Percent: 0.3}, {Window: "c", Percent: 0.7},
	}}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("Only(a, c) = %+v", got)
	}
	// Dropping a: the right column fills the workspace and b, c keep their shares.
	got, _ = l.Only(keep("b", "c"))
	if got.Root.Split != "v" || got.Root.Percent != 1 || !reflect.DeepEqual(got.Windows(), []string{"b", "c"}) {
		t.Errorf("Only(b, c) = %+v", got)
	}
	// One window left: wrapped in the workspace's split.
	got, _ = l.Only(keep("b"))
	if got.Root.Split != "h" || len(got.Root.Children) != 1 || got.Root.Children[0].Window != "b" || got.Root.Children[0].Percent != 1 {
		t.Errorf("Only(b) = %+v", got)
	}
	// Shares of the remaining siblings are scaled to fill the parent.
	three := Layout{Root: Node{Split: "h", Percent: 1, Children: []Node{{Window: "a", Percent: 0.5}, {Window: "b", Percent: 0.25}, {Window: "c", Percent: 0.25}}}}
	got, _ = three.Only(keep("b", "c"))
	if got.Root.Children[0].Percent != 0.5 || got.Root.Children[1].Percent != 0.5 {
		t.Errorf("rescaled = %+v", got)
	}
	if _, ok := l.Only(keep()); ok {
		t.Error("nothing kept must report false")
	}
}

func TestI3Workspaces(t *testing.T) {
	env, _ := i3Env(func(c call) (string, error) {
		if reflect.DeepEqual(c, call{"i3-msg", "-t", "get_tree"}) {
			return fixture(t, "i3-tree.json"), nil
		}
		return "", errors.New("unexpected")
	})
	got, err := Detect(env).(WorkspaceLister).Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name     string
		sessions int
		home     bool
		others   int
	}
	var rows []row
	for _, w := range got {
		r := row{name: w.Name, sessions: len(w.Sessions), home: w.Home, others: w.Others}
		for _, p := range w.Sessions {
			if p.Workspace != w.Name {
				t.Errorf("%s: placement on %q", w.Name, p.Workspace)
			}
		}
		rows = append(rows, r)
	}
	// 4: three tiled sessions and a floating one; 7 docs: a browser, a
	// session and an untitled window; 2: a browser alone.
	want := []row{{"4", 4, false, 0}, {"7 docs", 1, false, 2}, {"2", 0, false, 1}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("workspaces = %+v, want %+v", rows, want)
	}
	if !got[0].Sessions[3].Floating {
		t.Errorf("the floating session is not marked: %+v", got[0].Sessions)
	}
}

// claudio's own window, titled HomeTitle, is told apart from other windows;
// the scratchpad and empty workspaces are left out.
func TestI3WorkspacesHomeAndScratchpad(t *testing.T) {
	tree := `{"type":"root","nodes":[{"type":"output","nodes":[{"type":"con","name":"content","nodes":[
	  {"type":"workspace","name":"__i3_scratch","nodes":[],"floating_nodes":[{"type":"floating_con","nodes":[
	    {"type":"con","window":9,"name":"x","window_properties":{"window_role":"claudio-1a2b3c4d-0000-4000-8000-000000000000"}}]}]},
	  {"type":"workspace","name":"1","nodes":[
	    {"type":"con","window":10,"name":"claudio","window_properties":{"window_role":""}},
	    {"type":"con","window":11,"name":"a","window_properties":{"window_role":"claudio-aaaa"}},
	    {"type":"con","window":12,"name":"b","window_properties":{"window_role":"claudio-bbbb"}}]},
	  {"type":"workspace","name":"9","nodes":[]}]}]}]}`
	env, _ := i3Env(func(call) (string, error) { return tree, nil })
	got, err := Detect(env).(WorkspaceLister).Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "1" || !got[0].Home || got[0].Others != 0 || len(got[0].Sessions) != 2 {
		t.Fatalf("workspaces = %+v, want only 1 with claudio and two sessions", got)
	}
}
