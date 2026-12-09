package wm

import (
	"errors"
	"reflect"
	"testing"
)

func TestI3Workspace(t *testing.T) {
	env, _ := i3Env(func(c call) (string, error) {
		if reflect.DeepEqual(c, call{"i3-msg", "-t", "get_tree"}) {
			return fixture(t, "i3-tree.json"), nil
		}
		return "", errors.New("unexpected")
	})
	loc, ok := Detect(env).(Locator)
	if !ok {
		t.Fatal("i3 must locate windows")
	}
	cases := []struct {
		w    WindowID
		want string
		err  error
	}{
		{WindowID{Role: "claudio-bbbbbbbb-0000-4000-8000-000000000002"}, "4", nil},      // nested split
		{WindowID{Role: "claudio-ffffffff-0000-4000-8000-000000000005"}, "4", nil},      // floating
		{WindowID{Role: "claudio-dddddddd-0000-4000-8000-000000000004"}, "7 docs", nil}, // named workspace, inside tabs
		{WindowID{Marker: "window 203"}, "7 docs", nil},                                 // by title marker
		{WindowID{Role: "claudio-99999999-0000-4000-8000-000000000009"}, "", ErrNotFound},
		{WindowID{}, "", ErrNotFound},
	}
	for _, c := range cases {
		got, err := loc.Workspace(c.w)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("Workspace(%+v) = %q, %v; want %q, %v", c.w, got, err, c.want, c.err)
		}
	}
}

const scratchTree = `{"type":"root","nodes":[{"type":"output","name":"__i3","nodes":[
  {"type":"con","name":"content","nodes":[{"type":"workspace","name":"__i3_scratch","nodes":[],
   "floating_nodes":[{"type":"floating_con","nodes":[{"type":"con","window":9,"name":"x [1a2b3c4d]",
   "window_properties":{"window_role":"claudio-1a2b3c4d-0000-4000-8000-000000000000"}}]}]}]}]}]}`

func TestWorkspaceOfAScratchpadWindowIsEmpty(t *testing.T) {
	env, _ := i3Env(func(call) (string, error) { return scratchTree, nil })
	ws, err := Detect(env).(Locator).Workspace(ForSession(sid))
	if ws != "" || err != nil {
		t.Errorf("scratchpad: %q, %v", ws, err)
	}
}

func TestSwayLocatesByMarkerOnly(t *testing.T) {
	env, _ := fakeEnv(map[string]string{"XDG_CURRENT_DESKTOP": "sway"}, []string{"swaymsg"}, func(call) (string, error) { return scratchTree, nil })
	loc := Detect(env).(Locator)
	if _, err := loc.Workspace(WindowID{Role: "claudio-1a2b3c4d-0000-4000-8000-000000000000"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("sway has no roles; a role alone must not match: %v", err)
	}
	if _, err := loc.Workspace(WindowID{Marker: "[1a2b3c4d]"}); err != nil {
		t.Errorf("marker: %v", err)
	}
}
