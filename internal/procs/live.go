package procs

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/matiri132/claudio/internal/pathutil"
)

// LiveProcess represents a running claude instance and the cwd it was started in.
type LiveProcess struct {
	PID int
	Cwd string
	// SessionID is the session the process is working on, or "" when it
	// cannot be told. See sessionOf.
	SessionID string
}

// procRoot and registryDir are replaced in tests.
var (
	procRoot    = "/proc"
	registryDir = func() string { return filepath.Join(pathutil.ClaudeDir(), "sessions") }
)

// FindLiveProcesses scans /proc for claude processes belonging to the current
// user and returns each one's working directory. Linux-only.
//
// Identification: /proc/<pid>/comm == "claude". Falls back to scanning the
// cmdline for a "claude" basename when comm is something else (e.g. when the
// CLI is launched via a wrapper like `node /path/to/claude/cli.js`).
//
// Detection strategy: rely on cwd rather than an open file descriptor, because
// the CLI opens and closes the transcript per turn instead of holding it open.
func FindLiveProcesses() ([]LiveProcess, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	var out []LiveProcess
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		args, ok := claudeArgs(pid)
		if !ok || isHelper(args) {
			continue
		}
		cwd, err := os.Readlink(filepath.Join(procRoot, e.Name(), "cwd"))
		if err != nil {
			continue
		}
		out = append(out, LiveProcess{PID: pid, Cwd: cwd, SessionID: sessionOf(pid, args)})
	}
	return out, nil
}

// claudeArgs reports whether pid is a claude process and returns its command
// line.
func claudeArgs(pid int) ([]string, bool) {
	var args []string
	if data, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cmdline")); err == nil {
		for _, p := range bytes.Split(bytes.TrimRight(data, "\x00"), []byte{0}) {
			args = append(args, string(p))
		}
	}
	if data, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "comm")); err == nil {
		if strings.TrimSpace(string(data)) == "claude" {
			return args, true
		}
	}
	for _, s := range args {
		if filepath.Base(s) == "claude" || strings.HasSuffix(s, "/claude/cli.js") {
			return args, true
		}
	}
	return nil, false
}

// helperCommands are the claude subcommands that run no session of their
// own: the background-session supervisor (`claude daemon run`), the MCP
// server (`claude mcp serve`), the installer, diagnostics and the
// commands that manage background sessions from outside
// (https://code.claude.com/docs/en/cli-reference). Such a process names no
// session, so the cwd guess of the caller marked a closed session of its
// folder as open: the supervisor runs in the home directory.
var helperCommands = map[string]bool{
	"agents": true, "attach": true, "auth": true, "auto-mode": true, "daemon": true,
	"doctor": true, "gateway": true, "import": true, "install": true, "kill": true,
	"logs": true, "mcp": true, "plugin": true, "plugins": true, "purge": true,
	"respawn": true, "rm": true, "self-hosted-agent-proxy": true,
	"self-hosted-runner": true, "setup-token": true, "stop": true,
	"ultrareview": true, "update": true,
}

// isHelper reports whether a claude command line runs a helper subcommand:
// its first argument after the claude binary that is not a flag.
func isHelper(args []string) bool {
	start := 1 // detected by its comm: the binary is the first argument
	for i, a := range args {
		if filepath.Base(a) == "claude" || strings.HasSuffix(a, "/claude/cli.js") {
			start = i + 1
			break
		}
	}
	for _, a := range args[min(start, len(args)):] {
		if !strings.HasPrefix(a, "-") {
			return helperCommands[a]
		}
	}
	return false
}

// sessionOf names the session a claude process is working on, or "" when it
// cannot be told and the caller has to guess from the cwd.
//
// First source: the record Claude Code keeps for each running process in
// ~/.claude/sessions/<pid>.json. It follows /resume and /clear inside the
// process. It is not a documented interface, so it is trusted only when its
// procStart matches the process, which rules out a stale file left by an
// earlier process with the same pid.
//
// Second source: --resume or --session-id on the command line. Right for the
// session the process started with; stale once the user switches session
// inside it.
func sessionOf(pid int, args []string) string {
	if id := registeredSession(pid); id != "" {
		return id
	}
	return sessionFromArgs(args)
}

func registeredSession(pid int) string {
	data, err := os.ReadFile(filepath.Join(registryDir(), strconv.Itoa(pid)+".json"))
	if err != nil {
		return ""
	}
	var rec struct {
		PID       int    `json:"pid"`
		SessionID string `json:"sessionId"`
		ProcStart string `json:"procStart"`
	}
	if json.Unmarshal(data, &rec) != nil || rec.PID != pid || !isSessionID(rec.SessionID) {
		return ""
	}
	if rec.ProcStart != "" && rec.ProcStart != startTime(pid) {
		return ""
	}
	return rec.SessionID
}

// startTime is field 22 of /proc/<pid>/stat: when the process started, in
// clock ticks since boot. "" when it cannot be read.
func startTime(pid int) string {
	data, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	// The command name (field 2) may hold spaces and parentheses; the
	// fields after it start at the last ')'.
	i := bytes.LastIndexByte(data, ')')
	if i < 0 {
		return ""
	}
	fields := strings.Fields(string(data[i+1:]))
	const starttime = 22 - 3 // fields[0] is field 3 (state)
	if len(fields) <= starttime {
		return ""
	}
	return fields[starttime]
}

func sessionFromArgs(args []string) string {
	for _, a := range args {
		if a == "--fork-session" {
			return "" // the process writes to a new session, not the named one
		}
	}
	for i, a := range args {
		switch {
		case a == "--resume" || a == "-r" || a == "--session-id":
			if i+1 < len(args) && isSessionID(args[i+1]) {
				return args[i+1]
			}
		case strings.HasPrefix(a, "--resume="), strings.HasPrefix(a, "--session-id="):
			if v := a[strings.IndexByte(a, '=')+1:]; isSessionID(v) {
				return v
			}
		}
	}
	return ""
}

var sessionIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func isSessionID(s string) bool { return sessionIDRe.MatchString(s) }
