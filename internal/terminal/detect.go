package terminal

import (
	"os"
	"os/exec"
	"strings"
)

// Detect picks a terminal name from the registry using, in order:
//   1. $CLAUDIO_TERMINAL
//   2. $TERM_PROGRAM  (set by kitty, wezterm, ghostty, vscode, ...)
//   3. PATH probe in ProbeOrder
// Returns "" if nothing usable is found.
func Detect() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("CLAUDIO_TERMINAL"))); v != "" {
		if _, ok := Registry[v]; ok && inPath(v) {
			return v
		}
	}
	if tp := strings.ToLower(strings.TrimSpace(os.Getenv("TERM_PROGRAM"))); tp != "" {
		// TERM_PROGRAM uses friendly names; map a few that don't match registry keys.
		alias := map[string]string{
			"kitty":   "kitty",
			"wezterm": "wezterm",
			"ghostty": "ghostty",
		}
		if name, ok := alias[tp]; ok && inPath(name) {
			return name
		}
	}
	for _, name := range ProbeOrder {
		if inPath(name) {
			return name
		}
	}
	return ""
}

func inPath(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}
