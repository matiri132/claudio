package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/wm"
)

// LogPath returns the path where claudio writes diagnostics for each spawned
// terminal. Lives under $XDG_CACHE_HOME/claudio (or ~/.cache/claudio).
func LogPath() string {
	return filepath.Join(pathutil.CacheDir(), "last-spawn.log")
}

// selfPath returns the claudio binary the terminal must run. It is the
// running executable, so a binary under test (make try) launches sessions
// with itself and not with whatever `claudio` is installed in PATH.
var selfPath = os.Executable

// Spawn opens a new terminal window that runs `claudio run ...`, which in
// turn replaces itself with claude (see internal/launch). o.SessionID
// resumes a session; otherwise a fresh one starts in o.Cwd, with
// o.NewSessionID as its id when set and o.InitialPrompt as its first
// message. The process is detached so closing claudio does not kill it.
// If claude exits non-zero, the terminal pauses with a `read` prompt so
// the user can read the error before the window closes.
func Spawn(cfg config.Config, o launch.Options) error {
	if err := o.Validate(); err != nil {
		return err
	}
	claudeBin := cfg.Claude.Bin
	if claudeBin == "" {
		claudeBin = "claude"
	}
	if _, err := exec.LookPath(claudeBin); err != nil {
		return fmt.Errorf("claude binary %q not found in PATH", claudeBin)
	}
	self, err := selfPath()
	if err != nil {
		return fmt.Errorf("cannot locate the claudio binary: %w", err)
	}

	logPath := LogPath()
	_ = os.MkdirAll(filepath.Dir(logPath), 0o755)

	id := o.SessionID
	if id == "" {
		id = o.NewSessionID
	}
	return runScript(cfg, buildScript(self, o, logPath), wm.ForSession(id).Role)
}

// RunScript opens a new terminal window that executes script with the
// user's configured terminal emulator, detached from claudio so closing
// claudio does not kill it.
//
// The window inherits claudio's environment without the variables Claude
// Code sets for its own child processes: a terminal opened from a claudio
// that runs inside a Claude session must not look like part of it.
func RunScript(cfg config.Config, script string) error {
	return runScript(cfg, script, "")
}

// runScript is RunScript with an optional window role (see Spec.Role).
func runScript(cfg config.Config, script, role string) error {
	argv, err := resolveArgv(cfg, script, role)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return fmt.Errorf("terminal binary %q not found in PATH", argv[0])
	}

	c := exec.Command(argv[0], argv[1:]...)
	c.Stdin = nil
	c.Stdout = nil
	c.Stderr = nil
	c.Env, _ = launch.CleanEnv(os.Environ())
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Process.Release() }()
	return nil
}

// buildScript returns the shell script the terminal executes. It only
// carries what `claudio run` needs to rebuild the launch (cwd, session id,
// name, prompt); the claude arguments and environment are decided inside
// the terminal by `claudio run`.
func buildScript(self string, o launch.Options, logPath string) string {
	qCwd := shellSingleQuote(o.Cwd)
	qLog := shellSingleQuote(logPath)

	parts := []string{shellSingleQuote(self)}
	for _, a := range launch.RunArgs(o) {
		parts = append(parts, shellSingleQuote(a))
	}
	invocation := strings.Join(parts, " ")

	sessionLog := "session=(new)"
	switch {
	case o.SessionID != "":
		sessionLog = "session=" + o.SessionID
	case o.NewSessionID != "":
		sessionLog = "session=(new " + o.NewSessionID + ")"
	}
	qSession := shellSingleQuote(sessionLog)

	// Values reach printf as arguments, never spliced into its format
	// string, so a cwd with spaces or quotes cannot break the script.
	//
	// The block deliberately avoids `exec` so bash stays alive to handle a
	// non-zero exit code from claude with a `read` prompt — otherwise the
	// terminal closes too fast to see the error.
	return `set +e
LOG=` + qLog + `
mkdir -p "$(dirname "$LOG")"
{
  printf '[%s] spawn %s cwd=%s\n' "$(date '+%Y-%m-%d %H:%M:%S')" ` + qSession + ` ` + qCwd + `
} >> "$LOG"
cd ` + qCwd + ` || { echo "[claudio] cd failed" | tee -a "$LOG"; sleep 5; exit 2; }
` + invocation + `
code=$?
printf '[%s] exit=%d\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$code" >> "$LOG"
if [ "$code" -ne 0 ]; then
  echo
  echo "─────────────────────────────────────"
  echo "claude exited with code $code"
  echo "log: $LOG"
  echo
  printf 'press Enter to close... '
  read _
fi
exit $code
`
}

func resolveArgv(cfg config.Config, cmd, role string) ([]string, error) {
	if cfg.Terminal.Command != "" {
		// {role} lets a custom command pass the window role to its
		// emulator; it is replaced with "" when there is none.
		expanded := strings.NewReplacer("{cmd}", cmd, "{role}", role).Replace(cfg.Terminal.Command)
		return []string{"sh", "-c", expanded}, nil
	}
	name := strings.ToLower(strings.TrimSpace(cfg.Terminal.Name))
	if name == "" {
		return nil, errors.New("no terminal configured; run `claudio init` or set [terminal].name in config")
	}
	spec, ok := Registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown terminal %q; set [terminal].command for a custom one", name)
	}
	argv := spec.Argv(cmd)
	if role != "" && spec.Role != nil {
		argv = append(append([]string{argv[0]}, spec.Role(role)...), argv[1:]...)
	}
	return argv, nil
}
