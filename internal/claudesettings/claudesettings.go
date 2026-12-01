// Package claudesettings is the only code in claudio that edits Claude
// Code's user settings file (~/.claude/settings.json). Several features
// wire themselves into it (the statusline, the status hooks); funnelling
// them through one loader keeps unknown keys intact and every write atomic.
package claudesettings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/matiri132/claudio/internal/pathutil"
)

// Path returns the settings file location. $CLAUDE_SETTINGS overrides it.
func Path() string {
	if v := os.Getenv("CLAUDE_SETTINGS"); v != "" {
		return v
	}
	return filepath.Join(pathutil.ClaudeDir(), "settings.json")
}

// Settings is the decoded file. Keys claudio does not know about are kept
// as they were read.
type Settings map[string]any

// Load reads the settings file. A missing file yields empty settings and a
// nil error, so callers can treat "no file yet" as "nothing configured".
func Load() (Settings, error) {
	p := Path()
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return Settings{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Settings{}, nil
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", p, err)
	}
	if s == nil {
		s = Settings{}
	}
	return s, nil
}

// Save writes the settings atomically (temp file + rename) so a crash or a
// concurrent reader never sees a half-written file. The existing file mode
// is preserved; a new file is created 0644.
func Save(s Settings) error {
	p := Path()
	out, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".settings-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	return os.Rename(tmpName, p)
}

// Object returns s[key] as a JSON object, or nil when absent or of another
// type.
func (s Settings) Object(key string) map[string]any {
	m, _ := s[key].(map[string]any)
	return m
}
