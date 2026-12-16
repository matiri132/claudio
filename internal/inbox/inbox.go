// Package inbox sends a message to a running Claude Code session through
// the session's inbox socket, the one cross-session messaging opens
// (https://code.claude.com/docs/en/cross-session-messaging.md).
//
// The receiving Claude is told the message came from another session: it
// cannot approve a permission prompt, a /command in it arrives as plain
// text, and a session that bypasses permission prompts holds it until its
// user approves it. A session busy on a turn queues it.
//
// The docs give the socket's location through /status and the
// CLAUDE_CODE_MESSAGING_SOCKET variable of the session's own commands.
// From outside the session claudio looks for <pid>.sock in the directories
// Claude Code uses, which is how they are named on Linux today; a session
// without one (claude before 2.1.224, or messaging turned off) reports
// ErrNoInbox.
package inbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/matiri132/claudio/internal/pathutil"
)

// ErrNoInbox: the session has no inbox socket claudio can find.
var ErrNoInbox = errors.New("no inbox socket")

// Timeout bounds the connection and the write to one session.
const Timeout = 2 * time.Second

// Dirs are the directories that hold the sockets, in the order they are
// tried. Replaced in tests.
var Dirs = func() []string {
	var out []string
	if run := pathutil.RuntimeDir(); run != "" {
		out = append(out, filepath.Join(run, "cc-socks"))
	}
	return append(out, filepath.Join(os.TempDir(), "cc-socks-"+strconv.Itoa(os.Getuid())))
}

// Socket returns the inbox socket of the claude process pid, or "" when
// there is none.
func Socket(pid int) string {
	if pid <= 0 {
		return ""
	}
	for _, dir := range Dirs() {
		p := filepath.Join(dir, strconv.Itoa(pid)+".sock")
		if fi, err := os.Stat(p); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return p
		}
	}
	return ""
}

// line is a user message in the stream-json form the socket reads.
type line struct {
	Type    string  `json:"type"`
	Message message `json:"message"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Send delivers text to the session of the claude process pid.
func Send(pid int, text string) error {
	path := Socket(pid)
	if path == "" {
		return ErrNoInbox
	}
	return SendTo(path, text)
}

// SendTo writes text, as one user message, to the socket at path.
func SendTo(path, text string) error {
	data, err := json.Marshal(line{Type: "user", Message: message{Role: "user", Content: text}})
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", path, Timeout)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(Timeout))
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	return nil
}
