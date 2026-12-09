// Package status tells what each Claude session is doing right now:
// working, waiting for the user, or done. The information comes from
// Claude Code hooks: `claudio hooks install` registers a small script for a
// few session events, and the script writes one word per session under
// claudio's cache directory. This package installs the hooks and reads
// those words.
//
// Hook behaviour this relies on (Claude Code hooks reference,
// https://code.claude.com/docs/en/hooks, read 2026-12-01): command hooks
// receive a JSON object on stdin with `session_id` and `hook_event_name`;
// Notification adds `notification_type`; Stop does not fire when the user
// interrupts a turn; SessionEnd fires when a session terminates.
package status

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/claudesettings"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

//go:embed hook.sh
var hookScript string

// Events are the Claude Code hook events the script is registered for.
var Events = []string{"SessionStart", "UserPromptSubmit", "PostToolUse", "Notification", "Stop", "SessionEnd"}

// ScriptPath is where the hook script is installed.
func ScriptPath() string { return filepath.Join(pathutil.DataDir(), "status-hook.sh") }

// Dir is where the script writes one file per session.
func Dir() string { return filepath.Join(pathutil.CacheDir(), "status") }

// State is the last thing a session reported.
type State struct {
	Status string    // one of domain.Status*
	Since  time.Time // when it entered that status
}

// Read returns the state of one session. ok is false when the session never
// reported (hooks not installed, or it has not run since they were).
func Read(sessionID string) (State, bool) {
	if sessionID == "" || strings.ContainsAny(sessionID, "/\\") {
		return State{}, false
	}
	return readFile(filepath.Join(Dir(), sessionID))
}

// ReadAll returns the state of every session that has reported.
func ReadAll() map[string]State {
	entries, err := os.ReadDir(Dir())
	if err != nil {
		return nil
	}
	out := make(map[string]State, len(entries))
	for _, e := range entries {
		// The script writes through "<id>.tmp.<pid>" files; skip a leftover.
		if e.IsDir() || strings.Contains(e.Name(), ".tmp.") {
			continue
		}
		if st, ok := readFile(filepath.Join(Dir(), e.Name())); ok {
			out[e.Name()] = st
		}
	}
	return out
}

func readFile(path string) (State, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return State{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, false
	}
	switch word := strings.TrimSpace(string(data)); word {
	case domain.StatusWorking, domain.StatusWaiting, domain.StatusDone, domain.StatusIdle:
		return State{Status: word, Since: fi.ModTime()}, true
	}
	return State{}, false
}

// Effective is the status to show for a session: the reported one while its
// process is alive, nothing otherwise. A session that was killed, or whose
// terminal was closed, never gets to report that it stopped; without this
// it would look like it is still working.
func Effective(reported string, live bool) string {
	if !live {
		return ""
	}
	return reported
}

// Describe is the human wording of a status, for the describe card.
func Describe(status string) string {
	switch status {
	case domain.StatusWorking:
		return "working"
	case domain.StatusWaiting:
		return "waiting for your answer"
	case domain.StatusDone:
		return "finished its turn"
	case domain.StatusIdle:
		return "idle"
	}
	return ""
}

// hookCommand is the command registered for an event. The event name is
// passed as an argument because one script serves every event.
func hookCommand(event string) string {
	return shellQuote(ScriptPath()) + " " + event
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// isOurs reports whether a hook entry is one claudio registered, whatever
// event it was registered for.
func isOurs(hook any) bool {
	m, ok := hook.(map[string]any)
	if !ok {
		return false
	}
	cmd, _ := m["command"].(string)
	return scriptOf(cmd) != ""
}

// scriptOf returns the script path of a command claudio registered:
// '<dir>/claudio/status-hook.sh' <Event>. The directory is not compared
// with ScriptPath: it depends on $XDG_DATA_HOME, which another shell may
// not have, and the installation must be recognised from any of them.
func scriptOf(cmd string) string {
	if !strings.HasPrefix(cmd, "'") {
		return ""
	}
	end := strings.LastIndex(cmd, "' ")
	if end <= 0 {
		return ""
	}
	path := strings.ReplaceAll(cmd[1:end], `'\''`, "'")
	if filepath.Base(path) != "status-hook.sh" || filepath.Base(filepath.Dir(path)) != "claudio" {
		return ""
	}
	return path
}

// RefreshScript rewrites the hook script Claude's settings point to with
// this version's content, without touching the settings.
func RefreshScript() error {
	path := ScriptPath()
	if settings, err := claudesettings.Load(); err == nil {
		hooks, _ := settings["hooks"].(map[string]any)
		for _, v := range hooks {
			groups, _ := v.([]any)
			for _, g := range groups {
				gm, _ := g.(map[string]any)
				inner, _ := gm["hooks"].([]any)
				for _, h := range inner {
					hm, _ := h.(map[string]any)
					cmd, _ := hm["command"].(string)
					if p := scriptOf(cmd); p != "" {
						path = p
					}
				}
			}
		}
	}
	return os.WriteFile(path, []byte(hookScript), 0o755)
}

// Install writes the script and registers it for Events in Claude's
// settings. It is idempotent, and it leaves every other hook the user has,
// including other hooks on the same events, untouched.
func Install() error {
	p := ScriptPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(hookScript), 0o755); err != nil {
		return fmt.Errorf("write hook script: %w", err)
	}
	settings, err := claudesettings.Load()
	if err != nil {
		return err
	}
	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		if settings["hooks"] != nil {
			return fmt.Errorf("%s: \"hooks\" is not an object; not touching it", claudesettings.Path())
		}
		hooks = map[string]any{}
	}
	for _, ev := range Events {
		groups, _ := hooks[ev].([]any)
		groups = withoutOurs(groups)
		groups = append(groups, map[string]any{
			"hooks": []any{map[string]any{"type": "command", "command": hookCommand(ev)}},
		})
		hooks[ev] = groups
	}
	settings["hooks"] = hooks
	return claudesettings.Save(settings)
}

// Uninstall removes claudio's entries and nothing else. The script and the
// status files are left on disk; they are harmless once nothing calls them.
func Uninstall() error {
	settings, err := claudesettings.Load()
	if err != nil {
		return err
	}
	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		return nil
	}
	for ev, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		groups = withoutOurs(groups)
		if len(groups) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = groups
		}
	}
	if len(hooks) == 0 {
		delete(settings, "hooks")
	} else {
		settings["hooks"] = hooks
	}
	return claudesettings.Save(settings)
}

// withoutOurs drops claudio's hook from every matcher group, and drops the
// groups that end up empty.
func withoutOurs(groups []any) []any {
	var out []any
	for _, g := range groups {
		gm, ok := g.(map[string]any)
		if !ok {
			out = append(out, g)
			continue
		}
		inner, ok := gm["hooks"].([]any)
		if !ok {
			out = append(out, g)
			continue
		}
		var kept []any
		for _, h := range inner {
			if !isOurs(h) {
				kept = append(kept, h)
			}
		}
		if len(kept) == 0 {
			continue
		}
		if len(kept) != len(inner) {
			copyGroup := make(map[string]any, len(gm))
			for k, v := range gm {
				copyGroup[k] = v
			}
			copyGroup["hooks"] = kept
			g = copyGroup
		}
		out = append(out, g)
	}
	return out
}

// Installed returns the events claudio is registered for and the ones it
// is missing. Fully installed means missing is empty.
func Installed() (present, missing []string) {
	settings, err := claudesettings.Load()
	if err != nil {
		return nil, Events
	}
	hooks, _ := settings["hooks"].(map[string]any)
	for _, ev := range Events {
		found := false
		groups, _ := hooks[ev].([]any)
		for _, g := range groups {
			gm, _ := g.(map[string]any)
			inner, _ := gm["hooks"].([]any)
			for _, h := range inner {
				if isOurs(h) {
					found = true
				}
			}
		}
		if found {
			present = append(present, ev)
		} else {
			missing = append(missing, ev)
		}
	}
	return present, missing
}
