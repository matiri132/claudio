package wm

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
		{map[string]string{"XDG_CURRENT_DESKTOP": "i3", "DISPLAY": ":0"}, []string{"i3-msg", "xdotool"}, "i3", []string{"focus", "layouts", "headers", "workspaces"}},
		{map[string]string{"I3SOCK": "/run/i3"}, []string{"i3-msg"}, "i3", []string{"focus", "layouts", "headers", "workspaces"}},
		{map[string]string{"SWAYSOCK": "/run/sway"}, []string{"swaymsg"}, "sway", []string{"focus", "headers", "workspaces"}},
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
	// "board" and "board:2" exist: the next free name is used.
	if ws != "board:3" {
		t.Errorf("workspace = %q, want board:3", ws)
	}
	n := len(*calls)
	if (*calls)[n-2][1] != `workspace "board:3"` || !strings.HasPrefix((*calls)[n-1][1], "append_layout ") {
		t.Errorf("commands = %q", (*calls)[n-2:])
	}
	if !strings.HasPrefix(layoutFile, layoutDir()) {
		t.Errorf("layout file %q is not under %q, where i3 can read it", layoutFile, layoutDir())
	}
	if _, err := os.Stat(layoutFile); !os.IsNotExist(err) {
		t.Error("layout file left behind")
	}
	testkit.Golden(t, "append_layout.golden.json", []byte(layoutJSON+"\n"))

	// A free name is used as is; an empty name falls back to the saved one.
	if ws, _ := lm.Restore(layouts[1], ""); ws != "7 docs" {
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
