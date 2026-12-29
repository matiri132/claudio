package tui

import (
	"os"
	"os/exec"
	"testing"

	"github.com/matiri132/claudio/internal/wm"
)

// TestMain isolates the whole package: a temporary HOME and XDG dirs, so no
// test can read or write the real ~/.claude or ~/.cache, and a desktop with
// no window manager, so no test can focus or decorate a real window. Tests
// that need either set their own.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "claudio-tui-test-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": home + "/.config",
		"XDG_CACHE_HOME":  home + "/.cache",
		"XDG_DATA_HOME":   home + "/.local/share",
	} {
		os.Setenv(k, v)
	}
	focusEnv = func() wm.Env {
		return wm.Env{
			Getenv:   func(string) string { return "" },
			LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
			Run:      func(string, ...string) (string, error) { return "", exec.ErrNotFound },
		}
	}
	// The boards observer reads the window manager on every refresh; the
	// boards tests turn it back on (boardsTest).
	boardsObserving = false
	readFocus = func() wm.WindowID { return wm.WindowID{} }
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
