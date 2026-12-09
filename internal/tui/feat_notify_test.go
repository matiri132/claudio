package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/notify"
	"github.com/matiri132/claudio/internal/wm"
)

func groupWith(status string) []domain.Group {
	return []domain.Group{{Path: "/home/u/acme-api", Sessions: []domain.SessionSummary{
		{ID: "s1", Title: "nightly ETL retries", Status: status, Live: true},
	}}}
}

// recorder returns a notifier command that appends its arguments to a file
// instead of showing anything on the desktop.
func recorder(t *testing.T) (cmd []string, read func() string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "sent.txt")
	script := filepath.Join(dir, "notifier.sh")
	body := "#!/bin/sh\nprintf '%s|' \"$@\" >> '" + out + "'\nprintf '\\n' >> '" + out + "'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return []string{script}, func() string {
		b, _ := os.ReadFile(out)
		return string(b)
	}
}

func runCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestNotifyObserver(t *testing.T) {
	saved := notifyTracker
	t.Cleanup(func() { notifyTracker = saved })
	notifyTracker = notify.NewTracker()
	command, sent := recorder(t)
	cfg := config.Default()
	cfg.Notify.Command = command

	// Other observers (window headers) may return work; what matters here
	// is that nothing is sent to the notifier.
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWorking)))
	if got := sent(); got != "" {
		t.Fatalf("first load must not notify, recorder has %q", got)
	}
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWaiting)))
	if got := sent(); !strings.Contains(got, "acme-api: needs your answer|nightly ETL retries|") {
		t.Fatalf("waiting notification not sent, recorder has %q", got)
	}
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusDone)))
	if got := sent(); !strings.Contains(got, "acme-api: finished|nightly ETL retries|") {
		t.Fatalf("done notification not sent, recorder has %q", got)
	}
}

func TestNotifyDisabled(t *testing.T) {
	saved := notifyTracker
	t.Cleanup(func() { notifyTracker = saved })
	notifyTracker = notify.NewTracker()
	command, sent := recorder(t)
	off := false
	cfg := config.Default()
	cfg.Notify.Command = command
	cfg.Notify.Enabled = &off

	runLoadedObservers(cfg, groupWith(domain.StatusWorking))
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWaiting)))
	if sent() != "" {
		t.Fatalf("disabled but sent %q", sent())
	}
	// Turning it on later must not replay the transition that was skipped.
	on := true
	cfg.Notify.Enabled = &on
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWaiting)))
	if got := sent(); got != "" {
		t.Fatalf("no new transition: nothing must be sent, recorder has %q", got)
	}
}

func TestNotifyFailureWarnsOnce(t *testing.T) {
	savedT, savedW := notifyTracker, notifyWarned
	t.Cleanup(func() { notifyTracker, notifyWarned = savedT, savedW })
	notifyTracker, notifyWarned = notify.NewTracker(), false
	cfg := config.Default()
	cfg.Notify.Command = []string{"claudio-no-such-notifier"}

	runLoadedObservers(cfg, groupWith(domain.StatusWorking))
	msg := runNotifyOnly(cfg, groupWith(domain.StatusWaiting))
	if _, ok := msg.(notifyFailedMsg); !ok {
		t.Fatalf("missing notifier: msg = %T, want notifyFailedMsg", msg)
	}
	app := newTestApp(t)
	send(app, msg)
	if !strings.Contains(app.View(), "notifications off") {
		t.Error("failure not surfaced as a warning")
	}
	send(app, msg)
	if !notifyWarned {
		t.Error("warned flag not set")
	}
}

func TestNotifyConfigDefaultsOn(t *testing.T) {
	if !(config.NotifyConfig{}).On() {
		t.Error("notifications must default to on")
	}
	off := false
	if (config.NotifyConfig{Enabled: &off}).On() {
		t.Error("enabled = false ignored")
	}
}

// runNotifyOnly runs the observers and returns the notifier's message,
// skipping what other observers return.
func runNotifyOnly(cfg config.Config, groups []domain.Group) tea.Msg {
	cmd := runLoadedObservers(cfg, groups)
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			if m, ok := c().(notifyFailedMsg); ok {
				return m
			}
		}
		return nil
	}
	return msg
}

// On i3 the title says which workspace holds the session's window.
func TestNotifyNamesTheWorkspace(t *testing.T) {
	saved, savedEnv := notifyTracker, focusEnv
	t.Cleanup(func() { notifyTracker, focusEnv = saved, savedEnv })
	notifyTracker = notify.NewTracker()
	tree := `{"type":"root","nodes":[{"type":"workspace","name":"3","nodes":[
	  {"type":"con","window":7,"name":"acme-api [s1]","window_properties":{"window_role":"claudio-s1"}}]}]}`
	focusEnv = func() wm.Env {
		return wm.Env{
			Getenv:   func(k string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "i3"}[k] },
			LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
			Run: func(name string, args ...string) (string, error) {
				if len(args) == 2 && args[1] == "get_tree" {
					return tree, nil
				}
				return `[{"success":true}]`, nil
			},
		}
	}
	command, sent := recorder(t)
	cfg := config.Default()
	cfg.Notify.Command = command

	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWorking)))
	runCmd(runLoadedObservers(cfg, groupWith(domain.StatusWaiting)))
	if got := sent(); !strings.Contains(got, "(3) acme-api: needs your answer|") {
		t.Fatalf("workspace missing from the title, recorder has %q", got)
	}
}
