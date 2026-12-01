package pathutil

import (
	"os"
	"path/filepath"
	"strings"
)

// This package is the single place where claudio resolves the user's home
// and the XDG base directories. Every other package asks here, so a test or
// scripts/try.sh can isolate a whole run by setting HOME and XDG_*_HOME.
// TestNoDirectHomeLookups enforces it.

func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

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
