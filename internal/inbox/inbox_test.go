package inbox

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// shortDir is a temporary directory whose socket paths fit the 108-byte
// limit of a Unix socket address, which t.TempDir can pass.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "ib")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// listen serves one connection on dir/<pid>.sock and returns the line it
// reads.
func listen(t *testing.T, dir string, pid int) <-chan string {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(dir, strconv.Itoa(pid)+".sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- "accept: " + err.Error()
			return
		}
		defer c.Close()
		s, _ := bufio.NewReader(c).ReadString('\n')
		got <- s
	}()
	return got
}

func TestSendWritesOneUserLine(t *testing.T) {
	dir := shortDir(t)
	Dirs = func() []string { return []string{filepath.Join(dir, "missing"), dir} }
	t.Cleanup(func() { Dirs = defaultDirs })
	got := listen(t, dir, 4242)

	text := "rebase on main,\nthen run the tests — ñandú"
	if err := Send(4242, text); err != nil {
		t.Fatal(err)
	}
	raw := <-got
	if raw == "" || raw[len(raw)-1] != '\n' {
		t.Fatalf("line %q does not end in a newline", raw)
	}
	var l struct {
		Type    string `json:"type"`
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		t.Fatalf("line %q: %v", raw, err)
	}
	if l.Type != "user" || l.Message.Role != "user" || l.Message.Content != text {
		t.Fatalf("got %+v, want a user message with the text", l)
	}
}

func TestSendWithoutSocket(t *testing.T) {
	dir := shortDir(t)
	Dirs = func() []string { return []string{dir} }
	t.Cleanup(func() { Dirs = defaultDirs })
	// A plain file with the socket's name is not a socket.
	if err := os.WriteFile(filepath.Join(dir, "7.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int{0, 7, 8} {
		if err := Send(pid, "hi"); !errors.Is(err, ErrNoInbox) {
			t.Errorf("Send(%d) = %v, want ErrNoInbox", pid, err)
		}
	}
}

// A socket nobody listens on any more (the process died) fails to connect.
func TestSendToDeadSocket(t *testing.T) {
	dir := shortDir(t)
	path := filepath.Join(dir, "9.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if err := SendTo(path, "hi"); err == nil {
		t.Fatal("sent to a socket nobody listens on")
	}
}

var defaultDirs = Dirs
