// Package handoff implements "continue in a new session": the source
// session is asked, headlessly, to write a note about one part of its work,
// the note is stored, and a fresh session starts with it as first message.
//
// The package stops short of opening a terminal: it returns everything the
// caller needs to launch the new session (id, title, first message).
package handoff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Request is the message sent to the source session. focus is what the new
// session will work on and is included verbatim.
func Request(focus string) string {
	return "Another Claude Code session, started in this same directory, will take over one part of this work:\n\n" +
		focus + "\n\n" +
		"Write a handoff note for that session. Reply with the note in Markdown and nothing else, and do not use any tools.\n\n" +
		"Start the reply with a single line `Title: <summary>`, where the summary is 2 to 4 lowercase words with no ticket keys.\n\n" +
		"Include only the context needed for that part: decisions already made and why, relevant files and commands, " +
		"the current state, what remains to be done, and pitfalls found. Leave out the rest of the conversation.\n\n" +
		"Never include the values of secrets, tokens or credentials; refer to them by name only.\n\n" +
		"Write the title and the note in the language of this conversation."
}

// titleLine accepts the shapes models actually produce for a "Title: x"
// line: Markdown emphasis or a heading marker around the label, and a dash
// instead of the colon. The dash needs spaces on both sides so that prose
// such as "Title-case the headings" is not taken for a title line.
var titleLine = regexp.MustCompile("(?i)^\\s*(?:#+\\s*)?[*_`]*title[*_`]*\\s*(?::|\\s[-–—]\\s)\\s*(.*)$")

// ParseReply splits the model's reply into the short title and the handoff
// body. Only the first non-blank line can be the title line, so a later
// line of the note that happens to start with "Title:" stays in the body.
// Without a title line, title is "" and body is the whole reply, trimmed.
func ParseReply(reply string) (title, body string) {
	reply = strings.ReplaceAll(reply, "\r\n", "\n")
	trimmed := strings.TrimSpace(reply)
	first, rest, _ := strings.Cut(trimmed, "\n")
	m := titleLine.FindStringSubmatch(first)
	if m == nil {
		return "", trimmed
	}
	title = strings.TrimFunc(m[1], func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("*_`\"'", r)
	})
	return strings.Join(strings.Fields(title), " "), strings.TrimSpace(rest)
}

// Dir is where handoff notes are stored: <ClaudeDir>/handoffs.
func Dir() string { return filepath.Join(pathutil.ClaudeDir(), "handoffs") }

// Path is the note of the session that receives the handoff.
func Path(newSessionID string) string { return filepath.Join(Dir(), newSessionID+".md") }

// Note is a handoff written by one session for another.
type Note struct {
	FromTitle string // display title of the source session
	FromID    string // source session id
	Focus     string
	Body      string
	CreatedAt time.Time
}

// oneLine keeps a value on a single line: the header and the heading of
// the document are one line each, and titles come from user input.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Document renders the Markdown file content.
func (n Note) Document() string {
	// "-->" inside the title would end the comment early and leak the rest
	// of the header into the rendered document.
	from := strings.ReplaceAll(oneLine(n.FromTitle), "-->", "-- >")
	return fmt.Sprintf("<!-- claudio handoff · from %q (%s) · %s -->\n\n# Handoff: %s\n\n%s\n",
		from, n.FromID, n.CreatedAt.Format(time.RFC3339), oneLine(n.Focus), strings.TrimSpace(n.Body))
}

// Save writes Document() to Path(newSessionID) and returns that path. The
// note may quote paths, commands and decisions of a private project, so the
// directory and the file are readable by the owner only. The write is
// atomic: a reader never sees a half-written note.
func (n Note) Save(newSessionID string) (string, error) {
	// The id becomes a file name; anything that is not a plain name could
	// write outside Dir().
	if newSessionID == "" || newSessionID != filepath.Base(newSessionID) || newSessionID == "." || newSessionID == ".." {
		return "", fmt.Errorf("handoff: invalid session id %q", newSessionID)
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("handoff: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".handoff-*.tmp")
	if err != nil {
		return "", fmt.Errorf("handoff: %w", err)
	}
	path := Path(newSessionID)
	err = func() error {
		defer tmp.Close()
		if err := tmp.Chmod(0o600); err != nil {
			return err
		}
		if _, err := tmp.WriteString(n.Document()); err != nil {
			return err
		}
		return tmp.Sync()
	}()
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", fmt.Errorf("handoff: %w", err)
	}
	return path, nil
}

// InitialPrompt is the first message of the new session. The body travels
// in the message itself so the session can start without reading a file;
// the path is there for the user and for later reference.
func (n Note) InitialPrompt(file string) string {
	from := oneLine(n.FromTitle)
	if from == "" {
		from = n.FromID
	}
	return fmt.Sprintf("This session continues work handed off from %q; the handoff note is also saved at %s.\n\n---\n\n%s",
		from, file, strings.TrimSpace(n.Body))
}

// maxFocusTitle bounds the focus when it stands in for the model's title:
// the session list has one narrow column for titles.
const maxFocusTitle = 40

// SessionTitle builds the display title of the new session:
// "<T1> <T2> <summary>". summary is the model's title, else the focus cut
// to maxFocusTitle characters at a word boundary.
func SessionTitle(tickets []string, modelTitle, focus string) string {
	var parts []string
	for _, t := range tickets {
		if t = oneLine(t); t != "" {
			parts = append(parts, t)
		}
	}
	summary := oneLine(modelTitle)
	if summary == "" {
		summary = shorten(oneLine(focus), maxFocusTitle)
	}
	if summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, " ")
}

// shorten cuts s (already single-spaced) to at most max characters at a
// word boundary and drops trailing punctuation.
func shorten(s string, max int) string {
	if utf8.RuneCountInString(s) > max {
		var out string
		for _, w := range strings.Fields(s) {
			next := w
			if out != "" {
				next = out + " " + w
			}
			if utf8.RuneCountInString(next) > max {
				break
			}
			out = next
		}
		if out == "" {
			// A single word longer than the limit has no boundary to cut at.
			out = string([]rune(s)[:max])
		}
		s = out
	}
	return strings.TrimRightFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
}

// Runner executes the CLI and returns its stdout. Injectable so tests never
// run the real claude.
type Runner func(ctx context.Context, bin string, args []string, dir string, env []string) (stdout string, err error)

// maxStderr bounds how much of the CLI's stderr ends up in an error that
// the TUI shows on one line.
const maxStderr = 2000

// ExecRunner is the real Runner.
func ExecRunner(ctx context.Context, bin string, args []string, dir string, env []string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	// A nil Env makes os/exec inherit the whole environment, which would
	// silently undo the cleaning done by the caller.
	if env == nil {
		env = []string{}
	}
	cmd.Env = env
	// Without this, Wait blocks until every descendant holding the output
	// pipes exits, even after the context killed the CLI itself.
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("%s: %w", filepath.Base(bin), ctxErr)
	}
	msg := strings.TrimSpace(stderr.String())
	if len(msg) > maxStderr {
		msg = strings.ToValidUTF8(msg[len(msg)-maxStderr:], "")
	}
	if msg == "" {
		return "", fmt.Errorf("%s: %w", filepath.Base(bin), err)
	}
	return "", fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, msg)
}

// Source is the session that writes the handoff.
type Source struct {
	SessionID string
	Cwd       string
	Title     string
	Tickets   []string
}

// Result is what the caller needs to launch the new session.
type Result struct {
	NewSessionID string
	Title        string
	File         string // where the note was saved
	Prompt       string // first message of the new session
}

// Args returns the CLI arguments Generate uses. --fork-session together
// with --no-session-persistence answers from the source session's context
// without appending to its transcript or leaving a forked one behind.
func Args(sessionID, focus string) []string {
	return []string{"-p", "--resume", sessionID, "--fork-session", "--no-session-persistence", Request(focus)}
}

// Generate asks the source session for the handoff and saves it. bin is
// the claude binary ("claude" if empty); a nil run means ExecRunner.
// Nothing is written unless the session returned a usable note.
func Generate(ctx context.Context, bin string, src Source, focus string, run Runner, now time.Time) (Result, error) {
	if strings.TrimSpace(focus) == "" {
		return Result{}, errors.New("handoff: the focus is empty")
	}
	if src.SessionID == "" {
		return Result{}, errors.New("handoff: the source session has no id")
	}
	if src.Cwd == "" {
		return Result{}, errors.New("handoff: the source session has no recoverable cwd")
	}
	if bin == "" {
		bin = "claude"
	}
	if run == nil {
		run = ExecRunner
	}
	// claudio may itself run inside a Claude session; with the inherited
	// variables the CLI would treat this call as a child of that session.
	env, _ := launch.CleanEnv(os.Environ())
	out, err := run(ctx, bin, Args(src.SessionID, focus), src.Cwd, env)
	if err != nil {
		return Result{}, fmt.Errorf("handoff: asking session %s: %w", src.SessionID, err)
	}
	title, body := ParseReply(out)
	if body == "" {
		return Result{}, fmt.Errorf("handoff: session %s returned an empty note", src.SessionID)
	}
	note := Note{FromTitle: src.Title, FromID: src.SessionID, Focus: strings.TrimSpace(focus), Body: body, CreatedAt: now}
	id := launch.NewSessionID()
	file, err := note.Save(id)
	if err != nil {
		return Result{}, err
	}
	return Result{
		NewSessionID: id,
		Title:        SessionTitle(src.Tickets, title, focus),
		File:         file,
		Prompt:       note.InitialPrompt(file),
	}, nil
}
