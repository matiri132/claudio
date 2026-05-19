package pathutil

import (
	"os"
	"path/filepath"
	"strings"
)

func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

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
