package tui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/handoff"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/terminal"
	"github.com/matiri132/claudio/internal/titles"
)

// :handoff <focus> — continue one part of a session's work in a new
// session. The source session is asked, headlessly, for a note with only
// the context that part needs; the note is saved under ~/.claude/handoffs
// and a new session starts in the same directory with it as first message.

// handoffTimeout bounds the headless call that writes the note.
const handoffTimeout = 5 * time.Minute

var (
	handoffMu      sync.Mutex
	handoffRunning int
	// Replaced in tests.
	handoffRunner handoff.Runner = handoff.ExecRunner
	handoffSpawn                 = terminal.Spawn
)

func handoffPromptDir() string { return filepath.Join(pathutil.CacheDir(), "handoff-prompts") }

func startHandoff(cfg config.Config, s domain.SessionSummary, focus string) tea.Cmd {
	src := handoff.Source{SessionID: s.ID, Cwd: s.DisplayPath(), Title: displayTitle(s), Tickets: s.Tickets}
	return func() tea.Msg {
		handoffMu.Lock()
		handoffRunning++
		handoffMu.Unlock()
		defer func() {
			handoffMu.Lock()
			handoffRunning--
			handoffMu.Unlock()
		}()

		ctx, cancel := context.WithTimeout(context.Background(), handoffTimeout)
		defer cancel()
		res, err := handoff.Generate(ctx, cfg.Claude.Bin, src, focus, handoffRunner, time.Now())
		if err != nil {
			return ResultMsg{Err: "handoff: " + err.Error()}
		}
		// The first message goes through a file, not the terminal's
		// command line: it is long and it is the user's work context.
		dir := handoffPromptDir()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return ResultMsg{Err: "handoff: " + err.Error()}
		}
		promptFile := filepath.Join(dir, res.NewSessionID+".txt")
		if err := os.WriteFile(promptFile, []byte(res.Prompt), 0o600); err != nil {
			return ResultMsg{Err: "handoff: " + err.Error()}
		}
		err = handoffSpawn(cfg, launch.Options{
			Cwd:          src.Cwd,
			NewSessionID: res.NewSessionID,
			Name:         res.Title,
			PromptFile:   promptFile,
			WindowTitle:  newWindowTitle(cfg, src.Cwd, res.Title, res.NewSessionID),
			Title:        res.Title,
		})
		if err != nil {
			_ = os.Remove(promptFile)
			return ResultMsg{Err: fmt.Sprintf("handoff: note saved at %s, but the new session did not start: %v",
				pathutil.Display(res.File), err)}
		}
		return ResultMsg{Info: "handoff ready: " + truncate(res.Title, 40) + " — note at " + pathutil.Display(res.File), Reload: true}
	}
}

func init() {
	RegisterStatusBarPart(func([]domain.Group) string {
		handoffMu.Lock()
		defer handoffMu.Unlock()
		switch handoffRunning {
		case 0:
			return ""
		case 1:
			return "writing handoff…"
		}
		return fmt.Sprintf("writing %d handoffs…", handoffRunning)
	})

	RegisterCommand(Command{
		Names: []string{"handoff"},
		Usage: ":handoff [KEY.. ::] <focus>",
		Help:  "continue one part of the cursor's session in a new session; KEY.. :: picks its tickets",
		Run: func(a *App, rest string) tea.Cmd {
			s := a.Sessions().CursorSession()
			if s == nil {
				a.Sessions().Warn(":handoff needs a session under the cursor (open a project first)")
				return nil
			}
			tickets, focus, chosen := parseHandoffArgs(rest)
			if focus == "" {
				a.Sessions().Warn(":handoff [KEY.. ::] <what the new session will work on>")
				return nil
			}
			src := *s
			if chosen {
				// The new session is about these tickets only, whatever
				// the source session carries.
				src.Tickets = tickets
			}
			// Same rule as resume, move and delete: claudio does not start
			// a second claude process on a session that is running.
			if s.Live {
				a.Sessions().Warn("session is running — close it in Claude first, then :handoff")
				return nil
			}
			a.Sessions().Info("asking the session for a handoff note; the new session opens when it is ready")
			return startHandoff(a.Config(), src, focus)
		},
	})
}

// parseHandoffArgs reads ":handoff" arguments. "KEY [KEY..] :: focus"
// chooses the tickets of the new session, and ":: focus" gives it none;
// chosen is true in both cases. Without that prefix the whole text is the
// focus and the new session inherits every ticket of the source.
//
// The left side counts as a ticket list only when every word in it is an
// issue key, so a focus that happens to contain "::" is left alone.
func parseHandoffArgs(rest string) (tickets []string, focus string, chosen bool) {
	rest = strings.TrimSpace(rest)
	left, right, found := strings.Cut(rest, "::")
	if !found {
		return nil, rest, false
	}
	var keys []string
	for _, w := range strings.Fields(left) {
		k := titles.NormalizeKey(w)
		if !titles.IsTicket(k) {
			return nil, rest, false
		}
		keys = append(keys, k)
	}
	return keys, strings.TrimSpace(right), true
}
