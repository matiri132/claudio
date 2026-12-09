package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/procs"
	"github.com/matiri132/claudio/internal/sessionlabel"
	"github.com/matiri132/claudio/internal/ticketask"
	"github.com/matiri132/claudio/internal/titles"
	"github.com/matiri132/claudio/internal/transcript"
	"github.com/matiri132/claudio/internal/wm"
)

// runHook handles the commands claudio's own Claude Code hooks call.
func runHook(args []string) error {
	if len(args) == 0 || args[0] != "ticket" {
		return errors.New("usage: claudio hook ticket   (reads a UserPromptSubmit payload on stdin)")
	}
	return hookTicket(os.Stdin, os.Stdout)
}

// hookTicket reads the UserPromptSubmit payload and prints, for Claude's
// context, a request to offer the user a title with the issue keys they
// just typed. It prints nothing when there is nothing to offer, when the
// feature is off, and on any error: a hook must never get in the way of
// the session.
func hookTicket(r io.Reader, w io.Writer) error {
	cfg, err := config.Load()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if !cfg.Titles.AsksOnTicket() {
		return nil
	}
	var in ticketask.Input
	if json.NewDecoder(io.LimitReader(r, 32<<20)).Decode(&in) != nil {
		return nil
	}
	msg, err := ticketask.Ask(in)
	if err != nil || msg == "" {
		return nil
	}
	_, err = fmt.Fprintln(w, msg)
	return err
}

// runTitle sets a session's title from the command line. Claude runs it
// after the user accepts a title offered by `claudio hook ticket`; the
// session defaults to the one running the command.
func runTitle(args []string) error {
	fl := flag.NewFlagSet("title", flag.ContinueOnError)
	session := fl.String("session", os.Getenv("CLAUDE_CODE_SESSION_ID"), "session id (default: the Claude Code session running this command)")
	if err := fl.Parse(args); err != nil {
		return err
	}
	title := titles.Normalize(strings.Join(fl.Args(), " "))
	switch {
	case *session == "":
		return errors.New("no session: pass --session <id> or run it from a Claude Code session")
	case title == "":
		return errors.New("usage: claudio title [--session <id>] <title>")
	}
	path, err := transcriptOf(claudefs.ProjectsRoot(), *session)
	if err != nil {
		return err
	}
	// The session running this command is live by definition; any other is
	// live when a claude process works in its folder.
	live := *session == os.Getenv("CLAUDE_CODE_SESSION_ID") || folderBusy(path)
	outcome, err := titles.Set(*session, path, title, live)
	if err != nil {
		return err
	}
	relabel(*session, path, title)
	fmt.Printf("title set: %s\n", title)
	if outcome == titles.Deferred {
		fmt.Println("claudio, the window header and the status line show it now; it is written to the transcript when the session ends, and `claude --resume` lists it from then on.")
	}
	return nil
}

func transcriptOf(root, sessionID string) (string, error) {
	files, err := claudefs.ListJSONLs(root)
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if strings.TrimSuffix(filepath.Base(f), ".jsonl") == sessionID {
			return f, nil
		}
	}
	return "", fmt.Errorf("no transcript for session %s under %s", sessionID, root)
}

func folderBusy(transcriptPath string) bool {
	live, err := procs.FindLiveProcesses()
	if err != nil {
		return true // unknown: deferring is always safe
	}
	bucket := filepath.Base(filepath.Dir(transcriptPath))
	for _, p := range live {
		if claudefs.EncodeProjectDir(p.Cwd) == bucket {
			return true
		}
	}
	return false
}

// relabel redraws the session's window header and status line badge with
// the new title, as claudio does when the title changes from its TUI.
func relabel(sessionID, transcriptPath, title string) {
	cwd := sessionCwd(transcriptPath)
	if cwd == "" {
		return
	}
	cfg, _ := config.Load()
	meta, _ := metadata.Load()
	project := meta.DisplayName(cwd, filepath.Base(cwd))
	label := sessionlabel.Build(cfg.Clients, meta.ColorChoices(), cwd, project, title)
	_ = sessionlabel.WriteStatus(sessionID, label)
	if cfg.Terminal.Headers() {
		_ = sessionlabel.Decorate(wm.Detect(wm.SystemEnv()), sessionID, label)
	}
}

var errFound = errors.New("found")

// sessionCwd is the folder the session started in, from its transcript.
func sessionCwd(path string) string {
	cwd := ""
	_ = transcript.Scan(path, func(e transcript.Entry) error {
		if e.Cwd != "" {
			cwd = e.Cwd
			return errFound
		}
		return nil
	})
	return cwd
}
