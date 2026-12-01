// Package titles handles the title a person gives a session, as opposed to
// the one Claude generates: where it is stored, how issue keys are read
// from it, and how claudio writes it so `claude --resume` shows the same
// name.
//
// A title follows the convention `<TICKET> [<TICKET>...] <summary>`, for
// example "ACME-118 ACME-121 nightly ETL retries". The leading issue keys
// are the session's tickets; the first one is the main ticket.
//
// Three places can hold a title, in order of precedence:
//
//  1. A pending title: one set from claudio while the session was running.
//     claudio never writes to the transcript of a live session, so the
//     title waits here and is applied once the session ends.
//  2. ~/.claude/tab-titles/<session id>: a plain-text file kept by title
//     hooks and by other tools that follow the same convention. claudio
//     reads it, and updates it only when it already exists.
//  3. The transcript: the `custom-title` line that /rename appends.
package titles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/matiri132/claudio/internal/pathutil"
)

var ticketRe = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-[0-9]{1,7}$`)

// Parse splits a title into its leading issue keys and the rest.
func Parse(title string) (tickets []string, summary string) {
	fields := strings.Fields(title)
	i := 0
	for i < len(fields) && ticketRe.MatchString(fields[i]) {
		tickets = append(tickets, fields[i])
		i++
	}
	return tickets, strings.Join(fields[i:], " ")
}

// Normalize collapses whitespace and removes line breaks and control
// characters, so a title is always one printable line.
func Normalize(title string) string {
	clean := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, title)
	return strings.Join(strings.Fields(clean), " ")
}

func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.HasPrefix(id, ".")
}

// TabTitlesDir is ~/.claude/tab-titles.
func TabTitlesDir() string { return filepath.Join(pathutil.ClaudeDir(), "tab-titles") }

// PendingDir holds titles waiting for their session to end.
func PendingDir() string { return filepath.Join(pathutil.CacheDir(), "title-pending") }

func readLine(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(string(data), "\n")
	return Normalize(first)
}

// TabTitle returns the title in the tab-titles file of a session, or "".
func TabTitle(sessionID string) string {
	if !validID(sessionID) {
		return ""
	}
	return readLine(filepath.Join(TabTitlesDir(), sessionID))
}

// Pending returns the title waiting to be written for a session, or "".
func Pending(sessionID string) string {
	if !validID(sessionID) {
		return ""
	}
	return readLine(filepath.Join(PendingDir(), sessionID))
}

// Effective returns the title to show for a session: pending, then the
// tab-titles file, then the transcript's custom title. "" means the
// session has no title of its own.
func Effective(sessionID, transcriptTitle string) string {
	if t := Pending(sessionID); t != "" {
		return t
	}
	if t := TabTitle(sessionID); t != "" {
		return t
	}
	return Normalize(transcriptTitle)
}

func writeFileAtomic(path, content string, dirMode, fileMode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.WriteString(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, fileMode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// LastCustomTitle returns the last custom-title of a transcript, or "".
func LastCustomTitle(transcriptPath string) (string, error) {
	data, err := os.ReadFile(transcriptPath)
	if err != nil {
		return "", err
	}
	title := ""
	for _, line := range bytes.Split(data, []byte("\n")) {
		// Cheap pre-filter: transcripts are large and almost no line is a
		// title line.
		if !bytes.Contains(line, []byte(`"custom-title"`)) {
			continue
		}
		var e struct {
			Type        string `json:"type"`
			CustomTitle string `json:"customTitle"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "custom-title" {
			title = e.CustomTitle
		}
	}
	return title, nil
}

// AppendToTranscript records title in the transcript the way /rename does:
// a `custom-title` line and an `agent-name` line at the end of the file.
// It does nothing when the transcript's last custom title is already
// title. The caller must make sure the session is not running: two writers
// on one transcript can interleave lines.
func AppendToTranscript(transcriptPath, sessionID, title string) error {
	title = Normalize(title)
	if title == "" {
		return errors.New("empty title")
	}
	current, err := LastCustomTitle(transcriptPath)
	if err != nil {
		return err
	}
	if current == title {
		return nil
	}
	l1, err := json.Marshal(map[string]string{"type": "custom-title", "customTitle": title, "sessionId": sessionID})
	if err != nil {
		return err
	}
	l2, err := json.Marshal(map[string]string{"type": "agent-name", "agentName": title, "sessionId": sessionID})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(transcriptPath, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	var buf bytes.Buffer
	// A transcript whose last line has no newline would otherwise have the
	// title glued to it, corrupting both lines.
	if fi, err := f.Stat(); err == nil && fi.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, fi.Size()-1); err == nil && last[0] != '\n' {
			buf.WriteByte('\n')
		}
	}
	buf.Write(l1)
	buf.WriteByte('\n')
	buf.Write(l2)
	buf.WriteByte('\n')
	// One write call: O_APPEND makes it land as a unit.
	_, err = f.Write(buf.Bytes())
	return err
}

// Outcome says what Set did.
type Outcome int

const (
	// Written: the title is in the transcript.
	Written Outcome = iota + 1
	// Deferred: the session is running; the title is shown by claudio now
	// and will be written to the transcript when the session ends.
	Deferred
)

// Set gives a session a title. For a session that is not running it is
// written to the transcript straight away. For a running one it is stored
// as pending. In both cases an existing tab-titles file is updated so tools
// that read it agree with claudio.
func Set(sessionID, transcriptPath, title string, live bool) (Outcome, error) {
	title = Normalize(title)
	if title == "" {
		return 0, errors.New("empty title")
	}
	if !validID(sessionID) {
		return 0, fmt.Errorf("invalid session id %q", sessionID)
	}
	tab := filepath.Join(TabTitlesDir(), sessionID)
	if _, err := os.Stat(tab); err == nil {
		if err := writeFileAtomic(tab, title+"\n", 0o755, 0o644); err != nil {
			return 0, err
		}
	}
	if live {
		if err := writeFileAtomic(filepath.Join(PendingDir(), sessionID), title+"\n", 0o700, 0o600); err != nil {
			return 0, err
		}
		return Deferred, nil
	}
	if err := AppendToTranscript(transcriptPath, sessionID, title); err != nil {
		return 0, err
	}
	_ = os.Remove(filepath.Join(PendingDir(), sessionID))
	return Written, nil
}

// PendingIDs lists the sessions that have a title waiting.
func PendingIDs() []string {
	entries, err := os.ReadDir(PendingDir())
	if err != nil {
		return nil
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() && validID(e.Name()) && !strings.HasPrefix(e.Name(), ".tmp-") {
			ids = append(ids, e.Name())
		}
	}
	return ids
}

// Flush writes the pending title of a session that has stopped running to
// its transcript and forgets it. Calling it for a session with nothing
// pending is a no-op.
func Flush(sessionID, transcriptPath string) error {
	title := Pending(sessionID)
	if title == "" {
		return nil
	}
	if err := AppendToTranscript(transcriptPath, sessionID, title); err != nil {
		return err
	}
	return os.Remove(filepath.Join(PendingDir(), sessionID))
}

// IsTicket reports whether s has the shape of an issue key (ACME-118).
func IsTicket(s string) bool { return ticketRe.MatchString(s) }

// NormalizeKey upper-cases an issue key typed by hand ("acme-118").
func NormalizeKey(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// Format builds a title from its tickets and its summary.
func Format(tickets []string, summary string) string {
	parts := append([]string{}, tickets...)
	if s := Normalize(summary); s != "" {
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

func indexOf(list []string, key string) int {
	for i, k := range list {
		if k == key {
			return i
		}
	}
	return -1
}

// WithAdded returns title with keys appended to its tickets, skipping the
// ones it already has. The summary is untouched.
func WithAdded(title string, keys ...string) string {
	tickets, summary := Parse(title)
	for _, k := range keys {
		if indexOf(tickets, k) < 0 {
			tickets = append(tickets, k)
		}
	}
	return Format(tickets, summary)
}

// WithRemoved returns title without keys among its tickets. missing lists
// the keys that were not there.
func WithRemoved(title string, keys ...string) (result string, missing []string) {
	tickets, summary := Parse(title)
	for _, k := range keys {
		i := indexOf(tickets, k)
		if i < 0 {
			missing = append(missing, k)
			continue
		}
		tickets = append(tickets[:i], tickets[i+1:]...)
	}
	return Format(tickets, summary), missing
}

// WithMain returns title with key as its first ticket, adding it when it
// was not one of them. The other tickets keep their order.
func WithMain(title, key string) string {
	tickets, summary := Parse(title)
	if i := indexOf(tickets, key); i >= 0 {
		tickets = append(tickets[:i], tickets[i+1:]...)
	}
	return Format(append([]string{key}, tickets...), summary)
}
