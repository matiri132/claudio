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
)

// LogPath returns the path where claudio writes diagnostics for each spawned
// terminal. Lives under $XDG_CACHE_HOME/claudio (or ~/.cache/claudio).
func LogPath() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".cache")
	}
	return filepath.Join(base, "claudio", "last-spawn.log")
}

// Spawn launches a new terminal window running claude with cwd set. When
// sessionID is non-empty, claude resumes that session via `--resume <id>`;
// when empty, claude launches a fresh session in the given cwd (used by
// `:new` for project bootstrap). If initialPrompt is non-empty, it's
// passed as claude's positional prompt argument so the session opens with
// that input already submitted (e.g. "/init" to kick off auto-analysis).
// The process is detached so closing claudio does not kill it. If claude
// exits non-zero, the terminal pauses with a `read` prompt so the user
// can read the error before the window closes.
func Spawn(cfg config.Config, cwd, sessionID, initialPrompt string) error {
	if cwd == "" {
		return errors.New("session has no recoverable cwd")
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return fmt.Errorf("cwd %q does not exist", cwd)
	}
	claudeBin := cfg.Claude.Bin
	if claudeBin == "" {
		claudeBin = "claude"
	}
	if _, err := exec.LookPath(claudeBin); err != nil {
		return fmt.Errorf("claude binary %q not found in PATH", claudeBin)
	}

	logPath := LogPath()
	_ = os.MkdirAll(filepath.Dir(logPath), 0o755)

	script := buildScript(claudeBin, cwd, sessionID, initialPrompt, logPath)
	argv, err := resolveArgv(cfg, script)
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
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Process.Release() }()
	return nil
}

func buildScript(claudeBin, cwd, sessionID, initialPrompt, logPath string) string {
	qBin := shellSingleQuote(claudeBin)
	qCwd := shellSingleQuote(cwd)
	qLog := shellSingleQuote(logPath)

	// Resume an existing session when an id is provided; otherwise just run
	// claude in cwd for a fresh session (used by `:new`).
	claudeInvocation := qBin
	sessionLog := "session=(new)"
	if sessionID != "" {
		qID := shellSingleQuote(sessionID)
		claudeInvocation = qBin + " --resume " + qID
		sessionLog = "session=" + qID
	}
	// Optional initial prompt (e.g. "/init" for auto-initialization on
	// new projects). Passed as claude's positional [prompt] arg.
	if initialPrompt != "" {
		claudeInvocation += " " + shellSingleQuote(initialPrompt)
	}

	// The block deliberately avoids `exec` so bash stays alive to handle a
	// non-zero exit code from claude with a `read` prompt — otherwise the
	// terminal closes too fast to see the error.
	return `set +e
LOG=` + qLog + `
mkdir -p "$(dirname "$LOG")"
{
  printf '[%s] spawn ` + sessionLog + ` cwd=` + qCwd + ` bin=` + qBin + `\n' "$(date '+%Y-%m-%d %H:%M:%S')"
} >> "$LOG"
cd ` + qCwd + ` || { echo "[claudio] cd failed" | tee -a "$LOG"; sleep 5; exit 2; }
` + claudeInvocation + `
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

func resolveArgv(cfg config.Config, cmd string) ([]string, error) {
	if cfg.Terminal.Command != "" {
		expanded := strings.NewReplacer("{cmd}", cmd).Replace(cfg.Terminal.Command)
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
	return spec.Argv(cmd), nil
}
