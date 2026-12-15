package pathutil

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
)

// This package is the single place where claudio resolves the user's home
// and the XDG base directories. Every other package asks here, so a test or
// scripts/try.sh can isolate a whole run by setting HOME and XDG_*_HOME.
// TestNoDirectHomeLookups enforces it.

func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

// AccountHome is the home directory of the account running claudio, from
// the user database, when it differs from Home(); "" otherwise. It differs
// when HOME was moved, as scripts/try.sh does at level 2: the copied
// sessions still point under the account's home.
func AccountHome() string {
	h := accountHome()
	if h == "" || h == Home() {
		return ""
	}
	return h
}

var accountHome = sync.OnceValue(func() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.HomeDir
})

func xdg(env string, fallback ...string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return filepath.Join(append([]string{Home()}, fallback...)...)
}

// ConfigDir is $XDG_CONFIG_HOME/claudio (default ~/.config/claudio).
func ConfigDir() string { return filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "claudio") }

// CacheDir is $XDG_CACHE_HOME/claudio (default ~/.cache/claudio).
func CacheDir() string { return filepath.Join(xdg("XDG_CACHE_HOME", ".cache"), "claudio") }

// DataDir is $XDG_DATA_HOME/claudio (default ~/.local/share/claudio).
func DataDir() string { return filepath.Join(xdg("XDG_DATA_HOME", ".local", "share"), "claudio") }

// ClaudeDir is Claude Code's own directory, ~/.claude.
func ClaudeDir() string { return filepath.Join(Home(), ".claude") }

// RuntimeDir is $XDG_RUNTIME_DIR, where running programs keep their
// sockets; "" when the session sets none.
func RuntimeDir() string { return os.Getenv("XDG_RUNTIME_DIR") }

// Display returns p with the user's home directory replaced by "~".
func Display(p string) string {
	h := Home()
	if h == "" || p == "" {
		return p
	}
	if p == h {
		return "~"
	}
	if strings.HasPrefix(p, h+"/") {
		return "~" + p[len(h):]
	}
	return p
}

// FriendlyName returns a short, human-friendly label for a directory path.
// Uses the basename; renders the home directory as "~".
func FriendlyName(p string) string {
	if p == "" {
		return ""
	}
	if p == Home() {
		return "~"
	}
	return filepath.Base(p)
}
