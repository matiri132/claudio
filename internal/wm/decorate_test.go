package wm

import (
	"errors"
	"strings"
	"testing"
)

func TestI3DecorateByRole(t *testing.T) {
	env, calls := i3Env(func(call) (string, error) { return `[{"success":true},{"success":true}]`, nil })
	d := Decoration{Label: "ACME", Text: "ACME-118  nightly ETL retries", Background: "#7aa2f7", Foreground: "#1a1b26"}
	if err := Detect(env).(Decorator).Decorate(ForSession(sid), d); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %q", *calls)
	}
	cmd := (*calls)[0][1]
	for _, want := range []string{
		`[window_role="^claudio-1a2b3c4d-0000-4000-8000-000000000000$"] border normal, title_format "`,
		`<span background='#7aa2f7' foreground='#1a1b26'><b>  ACME  </b>  ACME-118  nightly ETL retries`,
		`</span>"`,
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("command missing %q:\n%s", want, cmd)
		}
	}
}

// One part of a chained command failing is a failure, and the title
// marker is tried next.
func TestI3DecoratePartialFailureFallsBack(t *testing.T) {
	env, calls := i3Env(func(c call) (string, error) {
		if strings.Contains(c[1], "window_role") {
			return `[{"success":true},{"success":false,"error":"x"}]`, nil
		}
		return `[ {"success": true}, {"success": true} ]`, nil
	})
	if err := Detect(env).(Decorator).Decorate(ForSession(sid), Decoration{Label: "A"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 2 || !strings.HasPrefix((*calls)[1][1], `[title="\\[1a2b3c4d\\]"] border normal`) {
		t.Errorf("calls = %q", *calls)
	}
	env, _ = i3Env(func(call) (string, error) { return fail, nil })
	if err := Detect(env).(Decorator).Decorate(ForSession(sid), Decoration{Label: "A"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("no window: %v", err)
	}
}

// A session title is written by a model. Whatever it contains must stay
// text: no Pango markup, no title_format placeholder, and no way out of the
// i3 quoted string into another command.
func TestDecorateCannotBeInjected(t *testing.T) {
	var got string
	env, _ := i3Env(func(c call) (string, error) { got = c[1]; return `[{"success":true},{"success":true}]`, nil })
	evil := Decoration{
		Label:      `ACME</b></span><span foreground='red'>`,
		Text:       `x"; exec rm -rf ~; "  %title & <i>it's</i> \ end` + "\nnew line\x1b[31m",
		Background: `#7aa2f7' font='72`,
		Foreground: "#zzzzzz",
	}
	if err := Detect(env).(Decorator).Decorate(ForSession(sid), evil); err != nil {
		t.Fatal(err)
	}
	head, quoted, ok := strings.Cut(got, `title_format "`)
	if !ok || !strings.HasPrefix(head, `[window_role=`) {
		t.Fatalf("command shape: %s", got)
	}
	if !strings.HasSuffix(quoted, `</span>"`) {
		t.Fatalf("the quoted argument does not end where it should: %s", got)
	}
	inner := strings.TrimSuffix(quoted, `"`)
	// Inside the quoted string every " and \ must be escaped.
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' {
			i++
			continue
		}
		if inner[i] == '"' {
			t.Fatalf("unescaped quote at %d: %s", i, inner)
		}
	}
	for _, bad := range []string{"<i>", "</b></span><span", "%title", "font='72", "\x1b", "\n"} {
		if strings.Contains(inner, bad) {
			t.Errorf("%q survived into the header: %s", bad, inner)
		}
	}
	for _, want := range []string{"&lt;i&gt;it&apos;s&lt;/i&gt;", "％title", "&amp;", "background='#555555'", "foreground='#ffffff'"} {
		if !strings.Contains(inner, want) {
			t.Errorf("missing %q in %s", want, inner)
		}
	}
}

func TestSwayDecoratesByTitle(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"SWAYSOCK": "/run/sway"}, []string{"swaymsg"}, func(call) (string, error) {
		return `[ { "success": true }, { "success": true } ]`, nil
	})
	if err := Detect(env).(Decorator).Decorate(ForSession(sid), Decoration{Label: "A"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0][1], `[title="\\[1a2b3c4d\\]"]`) {
		t.Errorf("calls = %q", *calls)
	}
}

func TestOnlyIPCManagersDecorate(t *testing.T) {
	for _, vars := range []map[string]string{{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, {"DISPLAY": ":0"}} {
		env, _ := fakeEnv(vars, []string{"hyprctl", "xdotool"}, func(call) (string, error) { return "", nil })
		if _, ok := Detect(env).(Decorator); ok {
			t.Errorf("%v must not claim headers", vars)
		}
	}
}
