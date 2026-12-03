// Package launch builds the `claude` invocation for a session and executes
// it. It is used twice per launch: the TUI turns Options into a
// `claudio run ...` command line for the terminal emulator, and `claudio
// run`, inside that terminal, turns the same Options into the real
// `claude` process.
//
// Doing the second step inside the terminal is deliberate. Whatever is
// decided there (arguments, and later environment variables) never
// travels on the terminal emulator's command line, which any local user
// can read from /proc/<pid>/cmdline, and does not depend on the emulator
// forwarding its client's environment.
package launch

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/wm"
)

// Options describes one launch of the Claude CLI.
type Options struct {
	// Cwd is the directory claude starts in. Required.
	Cwd string
	// SessionID resumes an existing session (`claude --resume <id>`).
	SessionID string
	// NewSessionID starts a fresh session with a known id
	// (`claude --session-id <uuid>`). Ignored when SessionID is set.
	NewSessionID string
	// Name is the display name of a fresh session (`claude --name`).
	Name string
	// InitialPrompt is submitted as the first message.
	InitialPrompt string
	// PromptFile holds the first message when it is long or should not
	// appear on the terminal emulator's command line (a handoff note).
	// `claudio run` reads it, deletes it and uses its content as
	// InitialPrompt. Ignored when InitialPrompt is set.
	PromptFile string
	// WindowTitle, when set, becomes the title of the terminal window and
	// stops Claude Code from replacing it with its own.
	WindowTitle string
	// Title is the session's display title ("ACME-118 nightly ETL"),
	// used for the window header and the status line badge. Name is used
	// when it is empty.
	Title string
}

// Validate reports the first problem that would make the launch fail.
func (o Options) Validate() error {
	if o.Cwd == "" {
		return errors.New("session has no recoverable cwd")
	}
	if fi, err := os.Stat(o.Cwd); err != nil || !fi.IsDir() {
		return fmt.Errorf("cwd %q does not exist", o.Cwd)
	}
	return nil
}

// Args returns the arguments passed to the claude binary, without the
// binary itself.
func Args(cfg config.Config, o Options) []string {
	var args []string
	switch {
	case o.SessionID != "":
		args = append(args, "--resume", o.SessionID)
	case o.NewSessionID != "":
		args = append(args, "--session-id", o.NewSessionID)
		if o.Name != "" {
			args = append(args, "--name", o.Name)
		}
	}
	if o.InitialPrompt != "" {
		args = append(args, o.InitialPrompt)
	}
	if cfg.Claude.RemoteControl {
		// --remote-control takes an optional name, so whatever follows it
		// would be read as that name. It goes last, after the prompt, where
		// nothing can follow it but the name itself.
		args = append(args, "--remote-control")
		if o.SessionID == "" && o.Name != "" {
			args = append(args, o.Name)
		}
	}
	return args
}

// inheritedSessionVars are set by Claude Code for the processes it spawns.
// When claudio itself runs inside a Claude session (a shell opened from
// one, a hook, an agent) they would be inherited by the sessions claudio
// launches, which then consider themselves children of that session; among
// other effects, such a session does not save its transcript, and one that
// inherits CLAUDE_JOB_DIR registers under the parent's background job and
// takes its name. Only these, and anything starting with
// CLAUDE_CODE_CHILD_, are dropped: CLAUDE_CODE_* variables that configure
// the CLI (Bedrock, Vertex, proxies) are left alone.
var inheritedSessionVars = map[string]bool{
	"AI_AGENT":                           true,
	"CLAUDECODE":                         true,
	"CLAUDE_PID":                         true,
	"CLAUDE_EFFORT":                      true,
	"CLAUDE_CODE_ENTRYPOINT":             true,
	"CLAUDE_CODE_EXECPATH":               true,
	"CLAUDE_CODE_VERSION":                true,
	"CLAUDE_CODE_SESSION_ID":             true,
	"CLAUDE_CODE_CHILD_SESSION":          true,
	"CLAUDE_CODE_SESSION_ATTENDED":       true,
	"CLAUDE_CODE_BRIDGE_SESSION_ID":      true,
	"CLAUDE_CODE_MESSAGING_SOCKET":       true,
	"CLAUDE_CODE_MESSAGING_TOKEN":        true,
	"CLAUDE_CODE_DISABLE_TERMINAL_TITLE": true,
	"CLAUDE_CODE_HOST_SHORT_TEMP_DIRS":   true,
	"CLAUDE_JOB_DIR":                     true,
}

// inheritedSessionPrefix covers the per-child variables Claude Code adds
// over time (CLAUDE_CODE_CHILD_SESSION, CLAUDE_CODE_CHILD_NOTES_DIR, ...).
const inheritedSessionPrefix = "CLAUDE_CODE_CHILD_"

func inherited(name string) bool {
	return inheritedSessionVars[name] || strings.HasPrefix(name, inheritedSessionPrefix)
}

// CleanEnv returns environ without the inherited session variables, and
// the sorted names of the ones it removed.
func CleanEnv(environ []string) (kept, removed []string) {
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if inherited(name) {
			removed = append(removed, name)
			continue
		}
		kept = append(kept, kv)
	}
	sort.Strings(removed)
	return kept, removed
}

// NewSessionID returns a random RFC 4122 version 4 UUID, the format
// `claude --session-id` requires.
func NewSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("launch: no entropy: " + err.Error())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// RunArgs is the inverse of ParseRunArgs: the arguments of `claudio run`
// that reproduce o.
func RunArgs(o Options) []string {
	args := []string{"run", "--cwd", o.Cwd}
	if o.SessionID != "" {
		args = append(args, "--session", o.SessionID)
	}
	if o.NewSessionID != "" {
		args = append(args, "--new-session", o.NewSessionID)
	}
	if o.Name != "" {
		args = append(args, "--name", o.Name)
	}
	if o.InitialPrompt != "" {
		args = append(args, "--prompt", o.InitialPrompt)
	}
	if o.PromptFile != "" {
		args = append(args, "--prompt-file", o.PromptFile)
	}
	if o.WindowTitle != "" {
		args = append(args, "--window-title", o.WindowTitle)
	}
	if o.Title != "" {
		args = append(args, "--title", o.Title)
	}
	return args
}

// ParseRunArgs decodes the arguments that follow `claudio run`.
func ParseRunArgs(args []string) (o Options, dryRun bool, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--dry-run" {
			dryRun = true
			continue
		}
		var dst *string
		switch a {
		case "--cwd":
			dst = &o.Cwd
		case "--session":
			dst = &o.SessionID
		case "--new-session":
			dst = &o.NewSessionID
		case "--name":
			dst = &o.Name
		case "--prompt":
			dst = &o.InitialPrompt
		case "--prompt-file":
			dst = &o.PromptFile
		case "--window-title":
			dst = &o.WindowTitle
		case "--title":
			dst = &o.Title
		default:
			return o, dryRun, fmt.Errorf("unknown flag %q", a)
		}
		if i+1 >= len(args) {
			return o, dryRun, fmt.Errorf("flag %s needs a value", a)
		}
		i++
		*dst = args[i]
	}
	if o.Cwd == "" {
		if wd, werr := os.Getwd(); werr == nil {
			o.Cwd = wd
		}
	}
	return o, dryRun, nil
}

// Plan is everything `claudio run` is about to do.
type Plan struct {
	Bin        string // resolved claude binary
	Cwd        string
	Args       []string // arguments after the binary
	Env        []string // environment of the new process
	EnvRemoved []string // names dropped from the inherited environment
	EnvSet     []string // names claudio adds to the environment
	Title      string   // terminal window title to set before starting, or ""
}

// disableTitleVar tells Claude Code not to write its own window title.
// Without it the label claudio sets is replaced as soon as claude starts.
const disableTitleVar = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE"

// NewPlan resolves the binary, the arguments and the environment.
func NewPlan(cfg config.Config, o Options, environ []string) (Plan, error) {
	if err := o.Validate(); err != nil {
		return Plan{}, err
	}
	bin := cfg.Claude.Bin
	if bin == "" {
		bin = "claude"
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return Plan{}, fmt.Errorf("claude binary %q not found in PATH", bin)
	}
	if o.InitialPrompt == "" && o.PromptFile != "" {
		data, err := os.ReadFile(o.PromptFile)
		if err != nil {
			return Plan{}, fmt.Errorf("prompt file: %w", err)
		}
		o.InitialPrompt = strings.TrimSpace(string(data))
		// Single use: the note it came from is kept elsewhere.
		_ = os.Remove(o.PromptFile)
	}
	env, removed := CleanEnv(environ)
	p := Plan{Bin: resolved, Cwd: o.Cwd, Args: Args(cfg, o), Env: env, EnvRemoved: removed}
	if title := wm.Sanitize(o.WindowTitle); title != "" {
		p.Title = title
		p.Env = append(p.Env, disableTitleVar+"=1")
		p.EnvSet = append(p.EnvSet, disableTitleVar)
	}
	return p, nil
}

// Describe renders the plan for `claudio run --dry-run`. Environment
// values are never printed, only the names that were removed.
func (p Plan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "bin: %s\n", p.Bin)
	fmt.Fprintf(&b, "cwd: %s\n", p.Cwd)
	for _, a := range p.Args {
		fmt.Fprintf(&b, "arg: %s\n", a)
	}
	for _, n := range p.EnvRemoved {
		fmt.Fprintf(&b, "env-removed: %s\n", n)
	}
	for _, n := range p.EnvSet {
		fmt.Fprintf(&b, "env-set: %s\n", n)
	}
	if p.Title != "" {
		fmt.Fprintf(&b, "title: %s\n", p.Title)
	}
	return b.String()
}

// titleOut is where the window title sequence is written: the controlling
// terminal, so it reaches the window even if stdout is redirected.
// Replaced in tests.
var titleOut = func() (io.WriteCloser, error) { return os.OpenFile("/dev/tty", os.O_WRONLY, 0) }

// Exec replaces the current process with claude. It only returns on error.
func (p Plan) Exec() error {
	if err := os.Chdir(p.Cwd); err != nil {
		return err
	}
	p.writeTitle()
	return syscall.Exec(p.Bin, append([]string{p.Bin}, p.Args...), p.Env)
}

// writeTitle labels the terminal window. A missing terminal is not an
// error: the session must start either way.
func (p Plan) writeTitle() {
	if p.Title == "" {
		return
	}
	w, err := titleOut()
	if err != nil {
		return
	}
	defer w.Close()
	_, _ = io.WriteString(w, wm.TitleSequence(p.Title))
}
