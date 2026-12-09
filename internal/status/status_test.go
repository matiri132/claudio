package status

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/claudesettings"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/testkit"
)

// runHook executes the installed script the way Claude Code does: event as
// argument, JSON payload on stdin.
func runHook(t *testing.T, event, payload string) {
	t.Helper()
	cmd := exec.Command("sh", ScriptPath(), event)
	cmd.Stdin = strings.NewReader(payload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hook %s failed: %v\n%s", event, err, out)
	}
	if len(out) != 0 {
		// stdout of SessionStart / UserPromptSubmit hooks is added to
		// Claude's context, so the script must print nothing.
		t.Fatalf("hook %s printed %q; it must be silent", event, out)
	}
}

func payload(id, extra string) string {
	return `{"session_id": "` + id + `", "transcript_path": "/x.jsonl", "cwd": "/w", "hook_event_name": "E"` + extra + `}`
}

func TestHookStateMachine(t *testing.T) {
	testkit.Home(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	want := func(step, st string) {
		t.Helper()
		got, ok := Read(id)
		if st == "" {
			if ok {
				t.Fatalf("%s: status = %q, want none", step, got.Status)
			}
			return
		}
		if !ok || got.Status != st {
			t.Fatalf("%s: status = %q (ok=%v), want %q", step, got.Status, ok, st)
		}
		if got.Since.IsZero() {
			t.Fatalf("%s: Since is zero", step)
		}
	}

	want("before any event", "")
	runHook(t, "SessionStart", payload(id, `, "source": "startup"`))
	want("SessionStart", domain.StatusIdle)
	runHook(t, "UserPromptSubmit", payload(id, `, "prompt": "hi"`))
	want("UserPromptSubmit", domain.StatusWorking)
	runHook(t, "Notification", payload(id, `, "message": "Claude needs your permission", "notification_type": "permission_prompt"`))
	want("permission prompt", domain.StatusWaiting)
	runHook(t, "PostToolUse", payload(id, `, "tool_name": "Bash"`))
	want("tool ran after approval", domain.StatusWorking)
	runHook(t, "Stop", payload(id, ``))
	want("Stop", domain.StatusDone)

	// A finished turn stays "done" when the idle notification arrives...
	runHook(t, "Notification", payload(id, `, "notification_type": "idle_prompt"`))
	want("idle_prompt after done", domain.StatusDone)
	// ...but an interrupted turn (no Stop) is released by it.
	runHook(t, "UserPromptSubmit", payload(id, ``))
	runHook(t, "Notification", payload(id, `, "notification_type": "idle_prompt"`))
	want("idle_prompt after an interrupted turn", domain.StatusIdle)

	// Notifications that are not a request for input change nothing.
	runHook(t, "Notification", payload(id, `, "notification_type": "auth_success"`))
	want("unrelated notification", domain.StatusIdle)
	runHook(t, "Notification", payload(id, `, "notification_type": "elicitation_dialog"`))
	want("MCP form", domain.StatusWaiting)

	runHook(t, "SessionEnd", payload(id, `, "reason": "prompt_input_exit"`))
	want("SessionEnd", "")
	if left, _ := filepath.Glob(filepath.Join(Dir(), "*.tmp.*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestHookIgnoresBadSessionIDs(t *testing.T) {
	home := testkit.Home(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		`{}`,
		`not json at all`,
		``,
		payload("../../escape", ``),
		payload(".hidden", ``),
		payload("a/b", ``),
	} {
		runHook(t, "Stop", p)
	}
	if entries, _ := os.ReadDir(Dir()); len(entries) != 0 {
		t.Errorf("status files written for invalid ids: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(home, ".cache", "escape")); err == nil {
		t.Error("hook wrote outside its directory")
	}
}

func TestReadAll(t *testing.T) {
	testkit.Home(t)
	if got := ReadAll(); len(got) != 0 {
		t.Fatalf("ReadAll without a directory = %v", got)
	}
	_ = os.MkdirAll(Dir(), 0o755)
	write := func(name, content string) {
		_ = os.WriteFile(filepath.Join(Dir(), name), []byte(content), 0o644)
	}
	write("a", "working\n")
	write("b", "waiting")
	write("c", "garbage\n")
	write("d.tmp.123", "done\n")
	write("e", "")
	got := ReadAll()
	if len(got) != 2 || got["a"].Status != domain.StatusWorking || got["b"].Status != domain.StatusWaiting {
		t.Errorf("ReadAll = %+v, want only a=working and b=waiting", got)
	}
	if _, ok := Read("../a"); ok {
		t.Error("Read accepted a path-like id")
	}
}

func TestEffective(t *testing.T) {
	if Effective(domain.StatusWorking, false) != "" {
		t.Error("a dead session must not look like it is working")
	}
	if Effective(domain.StatusWaiting, true) != domain.StatusWaiting {
		t.Error("a live session keeps its reported status")
	}
}

func readHooks(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(claudesettings.Path())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	h, _ := m["hooks"].(map[string]any)
	return h
}

// The user's own hooks, including ones on the same events and in the same
// matcher group as nothing of ours, must survive install and uninstall.
func TestInstallPreservesUserHooks(t *testing.T) {
	home := testkit.Home(t)
	p := filepath.Join(home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	orig := `{
	  "model": "opus",
	  "hooks": {
	    "Stop": [{"hooks": [{"type": "command", "command": "/usr/bin/my-stop-hook"}]}],
	    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "/usr/bin/guard"}]}],
	    "Notification": [{"matcher": "permission_prompt", "hooks": [{"type": "command", "command": "notify-send hi"}]}]
	  }
	}`
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	var before map[string]any
	_ = json.Unmarshal([]byte(orig), &before)

	if present, missing := Installed(); len(present) != 0 || len(missing) != len(Events) {
		t.Fatalf("before install: present=%v missing=%v", present, missing)
	}
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if err := Install(); err != nil { // idempotent
		t.Fatal(err)
	}
	if _, missing := Installed(); len(missing) != 0 {
		t.Fatalf("after install: missing=%v", missing)
	}
	hooks := readHooks(t)
	stop := hooks["Stop"].([]any)
	if len(stop) != 2 {
		t.Fatalf("Stop groups = %d, want the user's and ours exactly once: %v", len(stop), stop)
	}
	if hooks["PreToolUse"] == nil {
		t.Fatal("unrelated event removed")
	}
	raw, _ := os.ReadFile(p)
	for _, want := range []string{"/usr/bin/my-stop-hook", "/usr/bin/guard", "notify-send hi", `"model": "opus"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("settings lost %q", want)
		}
	}

	if err := Uninstall(); err != nil {
		t.Fatal(err)
	}
	var after map[string]any
	raw, _ = os.ReadFile(p)
	_ = json.Unmarshal(raw, &after)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("uninstall did not restore the original settings:\n got %v\nwant %v", after, before)
	}
}

func TestInstallOnEmptySettingsAndUninstallCleansUp(t *testing.T) {
	testkit.Home(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	hooks := readHooks(t)
	for _, ev := range Events {
		groups, _ := hooks[ev].([]any)
		if len(groups) != 1 {
			t.Errorf("%s: %d groups, want 1", ev, len(groups))
		}
	}
	if fi, err := os.Stat(ScriptPath()); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("script missing or not executable: %v", err)
	}
	if err := Uninstall(); err != nil {
		t.Fatal(err)
	}
	if readHooks(t) != nil {
		t.Error("an empty hooks object should be removed entirely")
	}
}

func TestInstallRefusesMalformedHooks(t *testing.T) {
	home := testkit.Home(t)
	p := filepath.Join(home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(`{"hooks": "oops"}`), 0o644)
	if err := Install(); err == nil {
		t.Fatal("hooks of an unexpected type: want an error instead of overwriting it")
	}
	raw, _ := os.ReadFile(p)
	if string(raw) != `{"hooks": "oops"}` {
		t.Errorf("settings were modified: %s", raw)
	}
}

// A home directory with a space or a quote must not break the command
// Claude Code runs through a shell.
func TestHookCommandSurvivesAwkwardHome(t *testing.T) {
	testkit.Home(t)
	base := filepath.Join(t.TempDir(), "it's my data")
	t.Setenv("XDG_DATA_HOME", base)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", hookCommand("Stop"))
	cmd.Stdin = strings.NewReader(payload("abc", ``))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("command failed: %v\n%s", err, out)
	}
	if st, ok := Read("abc"); !ok || st.Status != domain.StatusDone {
		t.Errorf("status = %+v ok=%v", st, ok)
	}
}

func TestHooksFoundFromAnotherDataDir(t *testing.T) {
	home := testkit.Home(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".config"))
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	installed := ScriptPath()
	t.Setenv("XDG_DATA_HOME", "")
	if _, missing := Installed(); len(missing) != 0 {
		t.Fatalf("hooks not recognised from another data dir: missing %v", missing)
	}
	_ = os.WriteFile(installed, []byte("old"), 0o755)
	if err := RefreshScript(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(installed); string(b) != hookScript {
		t.Error("the installed hook script was not refreshed")
	}
	if _, err := os.Stat(ScriptPath()); err == nil {
		t.Error("a second copy was written where the current environment points")
	}
	// Installing again from this environment replaces the entries: one per
	// event, pointing at the new path.
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	for _, ev := range Events {
		if n := len(readHooks(t)[ev].([]any)); n != 1 {
			t.Errorf("%s: %d entries after reinstalling from another dir", ev, n)
		}
	}
}

func TestScriptOf(t *testing.T) {
	cases := map[string]string{
		`'/home/u/.config/claudio/status-hook.sh' Stop`: "/home/u/.config/claudio/status-hook.sh",
		`'/home/u/it'\''s/claudio/status-hook.sh' Stop`: "/home/u/it's/claudio/status-hook.sh",
		`'/usr/bin/status-hook.sh' Stop`:                "",
		`/home/u/.config/claudio/status-hook.sh Stop`:   "",
		`'/home/u/.config/claudio/other.sh' Stop`:       "",
	}
	for cmd, want := range cases {
		if got := scriptOf(cmd); got != want {
			t.Errorf("scriptOf(%q) = %q, want %q", cmd, got, want)
		}
	}
}
