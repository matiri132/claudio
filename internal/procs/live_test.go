package procs

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const (
	idA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	idB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// fakeProc lays out /proc/<pid> and, when rec is not "", the Claude Code
// record ~/.claude/sessions/<pid>.json.
func fakeProc(t *testing.T, root, reg string, pid int, cmdline []string, start, rec string) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("comm", "claude\n")
	write("cmdline", strings.Join(cmdline, "\x00")+"\x00")
	// 52 fields; the command name holds a space and a ')' on purpose.
	fields := make([]string, 50)
	for i := range fields {
		fields[i] = "0"
	}
	fields[18] = start // field 22: state is field 3, these start at field 4
	write("stat", strconv.Itoa(pid)+" (cla ude)) S "+strings.Join(fields, " "))
	if err := os.Symlink("/work/yalo", filepath.Join(dir, "cwd")); err != nil {
		t.Fatal(err)
	}
	if rec != "" {
		if err := os.WriteFile(filepath.Join(reg, strconv.Itoa(pid)+".json"), []byte(rec), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func useFakes(t *testing.T) (root, reg string) {
	t.Helper()
	root, reg = t.TempDir(), t.TempDir()
	savedRoot, savedReg := procRoot, registryDir
	procRoot, registryDir = root, func() string { return reg }
	t.Cleanup(func() { procRoot, registryDir = savedRoot, savedReg })
	return root, reg
}

func sessionByPID(t *testing.T) map[int]string {
	t.Helper()
	live, err := FindLiveProcesses()
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]string{}
	for _, p := range live {
		if p.Cwd != "/work/yalo" {
			t.Errorf("pid %d: cwd %q", p.PID, p.Cwd)
		}
		out[p.PID] = p.SessionID
	}
	return out
}

// The record wins over the command line: the user resumed another session
// inside the process.
func TestSessionFromRegistryFollowsResumeInside(t *testing.T) {
	root, reg := useFakes(t)
	fakeProc(t, root, reg, 10, []string{"/bin/claude", "--resume", idA}, "500",
		`{"pid":10,"sessionId":"`+idB+`","procStart":"500"}`)
	if got := sessionByPID(t)[10]; got != idB {
		t.Errorf("session = %q, want %q from the record", got, idB)
	}
}

// A record whose procStart does not match belongs to an earlier process
// that had the same pid: fall back to the command line.
func TestStaleRegistryIsIgnored(t *testing.T) {
	root, reg := useFakes(t)
	fakeProc(t, root, reg, 11, []string{"/bin/claude", "--session-id", idA, "first prompt"}, "900",
		`{"pid":11,"sessionId":"`+idB+`","procStart":"500"}`)
	if got := sessionByPID(t)[11]; got != idA {
		t.Errorf("session = %q, want %q from the command line", got, idA)
	}
}

func TestSessionFromArgs(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"claude", "--resume", idA}, idA},
		{[]string{"claude", "-r", idA}, idA},
		{[]string{"claude", "--session-id=" + idA, "prompt"}, idA},
		{[]string{"claude", "--resume", idA, "--fork-session"}, ""},
		{[]string{"claude", "--resume", "fix the build"}, ""}, // picker search, not an id
		{[]string{"claude"}, ""},
		{[]string{"claude", "--continue"}, ""},
	}
	for _, c := range cases {
		if got := sessionFromArgs(c.args); got != c.want {
			t.Errorf("sessionFromArgs(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

// Without a record or a session flag the process cannot name its session.
func TestBareClaudeHasNoSession(t *testing.T) {
	root, reg := useFakes(t)
	fakeProc(t, root, reg, 12, []string{"/bin/claude"}, "500", "")
	if got, ok := sessionByPID(t)[12]; !ok || got != "" {
		t.Errorf("session = %q (found %v), want \"\"", got, ok)
	}
}

// The helper subcommands of claude run no session: they are not live
// sessions, and the caller must not guess one from their cwd. A session
// started with a prompt, or through the version binary, still counts.
func TestHelperProcessesAreNotSessions(t *testing.T) {
	root, reg := useFakes(t)
	fakeProc(t, root, reg, 20, []string{"/home/u/.local/bin/claude", "daemon", "run", "--origin", "transient"}, "500", "")
	fakeProc(t, root, reg, 21, []string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/claude/cli.js", "mcp", "serve"}, "500", "")
	fakeProc(t, root, reg, 22, []string{"claude", "--dangerously-skip-permissions", "update"}, "500", "")
	fakeProc(t, root, reg, 23, []string{"claude", "--model", "opus", "fix the daemon"}, "500", "")
	fakeProc(t, root, reg, 24, []string{"/home/u/.local/share/claude/versions/2.1.358", "--session-id", idA}, "500", "")
	fakeProc(t, root, reg, 25, []string{"claude", "bg-pty-host", "--", "/bin/claude", "--session-id", idB}, "500", "")
	got := sessionByPID(t)
	for _, pid := range []int{20, 21, 22} {
		if _, ok := got[pid]; ok {
			t.Errorf("helper pid %d listed as a session", pid)
		}
	}
	if s, ok := got[23]; !ok || s != "" {
		t.Errorf("a session started with a prompt: %q (found %v)", s, ok)
	}
	if got[24] != idA || got[25] != idB {
		t.Errorf("sessions named by flag: 24 = %q, 25 = %q", got[24], got[25])
	}
}
