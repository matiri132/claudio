package tui

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/sessionlabel"
	"github.com/matiri132/claudio/internal/wm"
)

// headerApp opens the TUI with session 1111 marked live, an i3 desktop
// whose commands are recorded, and a clean label cache.
func headerApp(t *testing.T) (*App, *[]string) {
	t.Helper()
	savedE, savedEnv := sessionEnrichers, focusEnv
	labelsMu.Lock()
	savedApplied := labelsApplied
	labelsApplied = map[string]string{}
	labelsMu.Unlock()
	t.Cleanup(func() {
		sessionEnrichers, focusEnv = savedE, savedEnv
		labelsMu.Lock()
		labelsApplied = savedApplied
		labelsMu.Unlock()
	})
	sessionEnrichers = append([]SessionEnricher{func(ss []domain.SessionSummary) {
		for i := range ss {
			if strings.HasPrefix(ss[i].ID, "1111") {
				ss[i].Live = true
			}
		}
	}}, sessionEnrichers...)
	var calls []string
	focusEnv = func() wm.Env {
		return wm.Env{
			Getenv: func(k string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "i3"}[k] },
			LookPath: func(tool string) (string, error) {
				if tool == "i3-msg" {
					return "/usr/bin/i3-msg", nil
				}
				return "", exec.ErrNotFound
			},
			Run: func(name string, args ...string) (string, error) {
				calls = append(calls, strings.Join(args, " "))
				return `[{"success":true},{"success":true}]`, nil
			},
		}
	}
	app := newTestApp(t)
	// Building the app already loaded the sessions once; start each test
	// from a clean record of applied labels.
	labelsMu.Lock()
	labelsApplied = map[string]string{}
	labelsMu.Unlock()
	return app, &calls
}

// cursorOn1111 opens acme-api and puts the cursor on session 1111. Live
// sessions sort first, so the position is found, not assumed.
func cursorOn1111(t *testing.T, app *App) {
	t.Helper()
	for i := 0; i < 3 && app.Sessions().mode != modeDetail; i++ {
		if g := app.Sessions().CursorGroup(); g != nil && strings.HasSuffix(g.Path, "acme-api") {
			press(app, "enter")
			break
		}
		press(app, "j")
	}
	for i := 0; i < 3; i++ {
		if s := app.Sessions().CursorSession(); s != nil && s.ID == live1111 {
			return
		}
		press(app, "j")
	}
	t.Fatal("cursor never reached session 1111")
}

func observe(app *App) {
	msg := loadSessionsCmd(nil)()
	if m, ok := msg.(sessionsLoadedMsg); ok {
		if cmd := runLoadedObservers(app.Config(), m.groups); cmd != nil {
			cmd()
		}
	}
}

const live1111 = "11111111-1111-4111-8111-111111111111"

func TestHeaderForLiveSessions(t *testing.T) {
	app, calls := headerApp(t)
	observe(app)
	if len(*calls) != 1 {
		t.Fatalf("calls = %q, want one header for the one live session", *calls)
	}
	c := (*calls)[0]
	for _, want := range []string{"[window_role=\"^claudio-" + live1111 + "$\"] border normal, title_format", "<b>  ACME-API  </b>  ACME-118 ACME-121  nightly ETL retries"} {
		if !strings.Contains(c, want) {
			t.Errorf("header command missing %q:\n%s", want, c)
		}
	}
	var badge struct{ Badge, BG, FG string }
	data, err := os.ReadFile(filepath.Join(sessionlabel.Dir(), live1111+".json"))
	if err != nil || json.Unmarshal(data, &badge) != nil || badge.Badge != "ACME-API · ACME-118" {
		t.Errorf("badge file: %s %v", data, err)
	}

	// Nothing changed: no new command.
	observe(app)
	if len(*calls) != 1 {
		t.Errorf("unchanged session decorated again: %q", *calls)
	}
}

func TestColorCommandRedecorates(t *testing.T) {
	app, calls := headerApp(t)
	observe(app)
	cursorOn1111(t, app)

	exec1(t, app, "color")
	if !strings.Contains(app.View(), "client acme-api: #") {
		t.Errorf(":color must show the current colour:\n%s", app.View())
	}
	if exec1(t, app, "color purple"); !strings.Contains(app.View(), ":color #rrggbb") {
		t.Error("an invalid colour must show the usage")
	}
	res, _ := exec1(t, app, "color #8B0000").(ResultMsg)
	if res.Err != "" || !res.Reload || !strings.Contains(res.Info, "acme-api is now #8b0000") {
		t.Fatalf("set: %+v", res)
	}
	observe(app)
	last := (*calls)[len(*calls)-1]
	if !strings.Contains(last, "background='#8b0000' foreground='#ffffff'") {
		t.Errorf("window not redrawn in the new colour: %s", last)
	}
	if res, _ := exec1(t, app, "color reset").(ResultMsg); !strings.Contains(res.Info, "back to its default colour") {
		t.Errorf("reset: %+v", res)
	}
	observe(app)
	if strings.Contains((*calls)[len(*calls)-1], "#8b0000") {
		t.Error("reset did not restore the default colour")
	}
}

func TestHeadersCanBeTurnedOff(t *testing.T) {
	app, calls := headerApp(t)
	off := false
	app.sessions.cfg.Terminal.SetHeader = &off
	observe(app)
	if len(*calls) != 0 {
		t.Errorf("set_header = false still decorates: %q", *calls)
	}
	if _, err := os.Stat(filepath.Join(sessionlabel.Dir(), live1111+".json")); err != nil {
		t.Error("the status line badge does not depend on set_header and must still be written")
	}
}
