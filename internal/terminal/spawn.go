package terminal

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/matiri132/ctui/internal/config"
)

// LogPath returns the path where ctui writes diagnostics for each spawned
// terminal. Lives under $XDG_CACHE_HOME/ctui (or ~/.cache/ctui).
func LogPath() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".cache")
	}
	return filepath.Join(base, "ctui", "last-spawn.log")
}

// Spawn launches a new terminal window running `claude --resume <sessionID>`
// with its working directory set to cwd. The process is detached so closing
// ctui does not kill it. If claude exits non-zero, the terminal pauses with a
// `read` prompt so the user can read the error before the window closes.
func Spawn(cfg config.Config, cwd, sessionID string) error {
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

	script := buildScript(claudeBin, cwd, sessionID, logPath)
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

func buildScript(claudeBin, cwd, sessionID, logPath string) string {
	qBin := shellSingleQuote(claudeBin)
	qCwd := shellSingleQuote(cwd)
	qID := shellSingleQuote(sessionID)
	qLog := shellSingleQuote(logPath)

	// The block deliberately avoids `exec` so bash stays alive to handle a
	// non-zero exit code from claude with a `read` prompt — otherwise the
	// terminal closes too fast to see the error.
	return `set +e
LOG=` + qLog + `
mkdir -p "$(dirname "$LOG")"
{
  printf '[%s] spawn session=` + qID + ` cwd=` + qCwd + ` bin=` + qBin + `\n' "$(date '+%Y-%m-%d %H:%M:%S')"
} >> "$LOG"
cd ` + qCwd + ` || { echo "[ctui] cd failed" | tee -a "$LOG"; sleep 5; exit 2; }
` + qBin + ` --resume ` + qID + `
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
		return nil, errors.New("no terminal configured; run `ctui init` or set [terminal].name in config")
	}
	spec, ok := Registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown terminal %q; set [terminal].command for a custom one", name)
	}
	return spec.Argv(cmd), nil
}
