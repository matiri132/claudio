package tui

import (
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/wm"
)

func stubFocus(t *testing.T, vars map[string]string, tools []string, reply string) *[][]string {
	t.Helper()
	saved := focusEnv
	t.Cleanup(func() { focusEnv = saved })
	var calls [][]string
	focusEnv = func() wm.Env {
		return wm.Env{
			Getenv: func(k string) string { return vars[k] },
			LookPath: func(tool string) (string, error) {
				for _, x := range tools {
					if x == tool {
						return "/usr/bin/" + tool, nil
					}
				}
				return "", exec.ErrNotFound
			},
			Run: func(name string, args ...string) (string, error) {
				calls = append(calls, append([]string{name}, args...))
				return reply, nil
			},
		}
	}
	return &calls
}

// Enter on a running session must focus its window, never start a second
// claude on the same transcript.
func TestEnterOnLiveSessionFocusesItsWindow(t *testing.T) {
	calls := stubFocus(t, map[string]string{"XDG_CURRENT_DESKTOP": "i3"}, []string{"i3-msg"}, `[{"success":true}]`)
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	app.Sessions().CursorSession().Live = true

	_, cmd := app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no command for a live session")
	}
	res, ok := cmd().(ResultMsg)
	if !ok || !strings.Contains(res.Info, "focused the window of ACME-118") {
		t.Fatalf("result = %#v", res)
	}
	if len(*calls) != 1 || (*calls)[0][0] != "i3-msg" || (*calls)[0][1] != `[window_role="^claudio-11111111-1111-4111-8111-111111111111$"] focus` {
		t.Errorf("calls = %q", *calls)
	}
	if app.Sessions().refreshing {
		t.Error("a focus must not be treated as a launch")
	}
}

func TestFocusFailuresAreExplained(t *testing.T) {
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	s := *app.Sessions().CursorSession()

	stubFocus(t, map[string]string{"XDG_CURRENT_DESKTOP": "i3"}, []string{"i3-msg"}, `[{"success":false,"error":"No window matches given criteria"}]`)
	if res, _ := focusSessionCmd(s)().(ResultMsg); !strings.Contains(res.Warn, "no window is labelled for it") {
		t.Errorf("not found: %+v", res)
	}
	stubFocus(t, map[string]string{"XDG_CURRENT_DESKTOP": "GNOME"}, nil, "")
	if res, _ := focusSessionCmd(s)().(ResultMsg); !strings.Contains(res.Warn, "cannot focus its window on this desktop") {
		t.Errorf("unsupported: %+v", res)
	}
}

func TestWindowTitleOfASession(t *testing.T) {
	app := newTestApp(t)
	selectSessionPrefix(t, app, "1111")
	v := app.Sessions()
	s := *v.CursorSession()
	if got := v.windowTitle(s); got != "acme-api · ACME-118 ACME-121 nightly ETL retries [11111111]" {
		t.Errorf("windowTitle = %q", got)
	}
	// A renamed project uses the name the user sees in the list.
	if err := v.meta.SetName("/home/u/acme-api", "Acme API"); err != nil {
		t.Fatal(err)
	}
	if got := v.windowTitle(s); !strings.HasPrefix(got, "Acme API · ") {
		t.Errorf("renamed project: %q", got)
	}
	off := false
	v.cfg.Terminal.SetTitle = &off
	if got := v.windowTitle(s); got != "" {
		t.Errorf("set_title = false: %q", got)
	}
	if got := newWindowTitle(v.cfg, "/w/acme", "x", "abc"); got != "" {
		t.Errorf("set_title = false for a new session: %q", got)
	}
	v.cfg.Terminal.SetTitle = nil
	if got := newWindowTitle(v.cfg, "/w/acme-api", "", "9f8e7d6c-1"); got != "acme-api [9f8e7d6c]" {
		t.Errorf("new session: %q", got)
	}
}
