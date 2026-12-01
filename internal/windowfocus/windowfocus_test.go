package windowfocus

import (
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestMarker(t *testing.T) {
	cases := map[string]string{
		"11111111-1111-4111-8111-111111111111": "[11111111]",
		"1A2B3c4d-ffff":                        "[1a2b3c4d]",
		"abc":                                  "[abc]",
		"":                                     "",
		"../../x":                              "[x]",
	}
	for in, want := range cases {
		if got := Marker(in); got != want {
			t.Errorf("Marker(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLabel(t *testing.T) {
	const id = "1a2b3c4d-0000-4000-8000-000000000000"
	cases := []struct{ project, title, want string }{
		{"acme-api", "ACME-118 nightly ETL retries", "acme-api · ACME-118 nightly ETL retries [1a2b3c4d]"},
		{"acme-api", "", "acme-api [1a2b3c4d]"},
		{"acme-api", "(untitled)", "acme-api [1a2b3c4d]"},
		{"", "only a title", "only a title [1a2b3c4d]"},
		{"", "", "[1a2b3c4d]"},
	}
	for _, c := range cases {
		if got := Label(c.project, c.title, id); got != c.want {
			t.Errorf("Label(%q, %q) = %q, want %q", c.project, c.title, got, c.want)
		}
	}
	long := Label("acme-api", strings.Repeat("very long title ", 20), id)
	if !strings.HasSuffix(long, "… [1a2b3c4d]") || len([]rune(long)) > maxLabel+len(" [1a2b3c4d]") {
		t.Errorf("long label not cut before the marker: %q (%d runes)", long, len([]rune(long)))
	}
}

// A title is model-written text placed inside an escape sequence. It must
// not be able to end that sequence and start another.
func TestTitleSequenceCannotBeEscaped(t *testing.T) {
	evil := "ok\x07\x1b]52;c;ZXZpbA==\x07 \x1b[31mred\nline\x9b2J"
	seq := TitleSequence(evil)
	if !strings.HasPrefix(seq, "\x1b]2;") || !strings.HasSuffix(seq, "\x07") {
		t.Fatalf("not an OSC 2 sequence: %q", seq)
	}
	inner := seq[len("\x1b]2;") : len(seq)-1]
	for _, r := range inner {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("control character %U survived inside the title: %q", r, inner)
		}
	}
	if inner != "ok]52;c;ZXZpbA== [31mred line2J" {
		t.Errorf("sanitized title = %q", inner)
	}
}

type call struct {
	name string
	args []string
}

func fakeEnv(vars map[string]string, tools []string, reply func(name string, args []string) (string, error)) (Env, *[]call) {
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
			calls = append(calls, call{name, args})
			return reply(name, args)
		},
	}, &calls
}

const sid = "1a2b3c4d-0000-4000-8000-000000000000"

func TestFocusI3(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"XDG_CURRENT_DESKTOP": "i3", "DISPLAY": ":0"}, []string{"i3-msg", "xdotool"},
		func(string, []string) (string, error) { return `[{"success":true}]`, nil })
	tool, err := Focus(env, sid)
	if err != nil || tool != "i3-msg" {
		t.Fatalf("Focus = %q, %v", tool, err)
	}
	// One argument, brackets escaped for the regex and backslashes escaped
	// for the i3 quoted string; i3 is preferred over xdotool because it
	// also switches workspace.
	want := []call{{"i3-msg", []string{`[title="\\[1a2b3c4d\\]"] focus`}}}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls = %q, want %q", *calls, want)
	}

	// The reply i3 gives when nothing matches (observed on i3: the command
	// exits 0 and reports the failure in JSON).
	env, _ = fakeEnv(map[string]string{"I3SOCK": "/run/i3.sock"}, []string{"i3-msg"},
		func(string, []string) (string, error) {
			return "ERROR: No window matches given criteria\n" + `[{"success":false,"error":"No window matches given criteria"}]`, nil
		})
	if _, err := Focus(env, sid); !errors.Is(err, ErrNotFound) {
		t.Errorf("no match: err = %v, want ErrNotFound", err)
	}
}

func TestFocusSwayAndHyprland(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"SWAYSOCK": "/run/sway.sock"}, []string{"swaymsg"},
		func(string, []string) (string, error) { return `[ { "success": true } ]`, nil })
	if tool, err := Focus(env, sid); err != nil || tool != "swaymsg" || (*calls)[0].name != "swaymsg" {
		t.Errorf("sway: %q %v %q", tool, err, *calls)
	}
	env, calls = fakeEnv(map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, []string{"hyprctl"},
		func(string, []string) (string, error) { return "ok", nil })
	tool, err := Focus(env, sid)
	if err != nil || tool != "hyprctl" || !reflect.DeepEqual((*calls)[0].args, []string{"dispatch", "focuswindow", `title:\[1a2b3c4d\]`}) {
		t.Errorf("hyprland: %q %v %q", tool, err, *calls)
	}
}

func TestFocusXdotool(t *testing.T) {
	env, calls := fakeEnv(map[string]string{"DISPLAY": ":0", "XDG_CURRENT_DESKTOP": "XFCE"}, []string{"xdotool"},
		func(_ string, args []string) (string, error) {
			if args[0] == "search" {
				return "111\n222\n", nil
			}
			return "", nil
		})
	tool, err := Focus(env, sid)
	if err != nil || tool != "xdotool" {
		t.Fatalf("Focus = %q, %v", tool, err)
	}
	want := []call{
		{"xdotool", []string{"search", "--name", `\[1a2b3c4d\]`}},
		{"xdotool", []string{"windowactivate", "222"}},
	}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls = %q, want %q", *calls, want)
	}

	env, _ = fakeEnv(map[string]string{"DISPLAY": ":0"}, []string{"xdotool"},
		func(string, []string) (string, error) { return "", errors.New("exit status 1") })
	if _, err := Focus(env, sid); !errors.Is(err, ErrNotFound) {
		t.Errorf("no window: err = %v", err)
	}
}

func TestFocusUnsupported(t *testing.T) {
	// GNOME on Wayland: no display variable for X tools, no IPC we know.
	env, calls := fakeEnv(map[string]string{"XDG_CURRENT_DESKTOP": "GNOME", "WAYLAND_DISPLAY": "wayland-0"}, []string{"xdotool"},
		func(string, []string) (string, error) { return "", nil })
	if _, err := Focus(env, sid); !errors.Is(err, ErrUnsupported) || len(*calls) != 0 {
		t.Errorf("err = %v, calls = %q", err, *calls)
	}
	// i3 session but the tool is missing, and no xdotool either.
	env, _ = fakeEnv(map[string]string{"XDG_CURRENT_DESKTOP": "i3", "DISPLAY": ":0"}, nil,
		func(string, []string) (string, error) { return "", nil })
	if _, err := Focus(env, sid); !errors.Is(err, ErrUnsupported) {
		t.Errorf("missing tools: err = %v", err)
	}
	if _, err := Focus(env, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("empty id: err = %v", err)
	}
}
