package procs

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// LiveProcess represents a running claude instance and the cwd it was started in.
type LiveProcess struct {
	PID int
	Cwd string
}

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
	entries, err := os.ReadDir("/proc")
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
		if !isClaudeProcess(pid) {
			continue
		}
		cwd, err := os.Readlink(filepath.Join("/proc", e.Name(), "cwd"))
		if err != nil {
			continue
		}
		out = append(out, LiveProcess{PID: pid, Cwd: cwd})
	}
	return out, nil
}

func isClaudeProcess(pid int) bool {
	commPath := filepath.Join("/proc", strconv.Itoa(pid), "comm")
	if data, err := os.ReadFile(commPath); err == nil {
		if strings.TrimSpace(string(data)) == "claude" {
			return true
		}
	}
	cmdlinePath := filepath.Join("/proc", strconv.Itoa(pid), "cmdline")
	data, err := os.ReadFile(cmdlinePath)
	if err != nil {
		return false
	}
	parts := bytes.Split(data, []byte{0})
	for _, p := range parts {
		s := string(p)
		base := filepath.Base(s)
		if base == "claude" {
			return true
		}
		if strings.HasSuffix(s, "/claude/cli.js") {
			return true
		}
	}
	return false
}
