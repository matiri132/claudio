// Package statusline manages the claudio-owned Claude statusline script:
// installation into ~/.claude/settings.json, uninstall/restore, and reading
// the cached JSON the script writes on every render so the TUI banner can
// display real rate-limit percentages from the user's Pro/Max subscription.
package statusline

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

//go:embed script.sh
var scriptContent string

// Data is the structured subset of Claude's statusline JSON input we care
// about. Claude pipes a JSON object to its configured statusline command;
// our script tees it to disk and we unmarshal it here. RateLimits and
// Model are account-global; ContextWindow is per-session.
//
// ResetsAt is the Unix timestamp (seconds since epoch) at which each
// rate-limit window rolls over — Claude emits this alongside the used
// percentage so callers can render a "resets in Nh Mm" countdown.
type Data struct {
	SessionID  string `json:"session_id"`
	RateLimits struct {
		FiveHour struct {
			UsedPercentage float64 `json:"used_percentage"`
			ResetsAt       int64   `json:"resets_at"`
		} `json:"five_hour"`
		SevenDay struct {
			UsedPercentage float64 `json:"used_percentage"`
			ResetsAt       int64   `json:"resets_at"`
		} `json:"seven_day"`
	} `json:"rate_limits"`
	ContextWindow struct {
		UsedPercentage float64 `json:"used_percentage"`
	} `json:"context_window"`
	Model struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
}

// ScriptPath is where claudio's statusline script lives on disk after install.
// Lives under $XDG_DATA_HOME so the user's $XDG_CONFIG_HOME stays editable.
func ScriptPath() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(base, "claudio", "statusline.sh")
}

// cacheBase returns the parent directory under XDG_CACHE_HOME that holds
// claudio's per-session statusline caches.
func cacheBase() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".cache")
	}
	return filepath.Join(base, "claudio")
}

// SessionsDir is where per-session statusline cache files live, one JSON
// per Claude session UUID. The script writes to this dir on every render.
func SessionsDir() string {
	return filepath.Join(cacheBase(), "sessions")
}

// CachePath is the legacy global cache used as a fallback by older script
// versions that didn't expose session_id. Kept for the install-status
// output.
func CachePath() string {
	return filepath.Join(cacheBase(), "last-statusline.json")
}

func backupPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".config")
	}
	return filepath.Join(base, "claudio", "statusline-backup.json")
}

func settingsPath() string {
	if v := os.Getenv("CLAUDE_SETTINGS"); v != "" {
		return v
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude", "settings.json")
}

// Install writes the claudio statusline script and rewires
// ~/.claude/settings.json to point at it. The previous statusLine value
// (if any) is saved to statusline-backup.json so Uninstall can restore it.
func Install() error {
	p := ScriptPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(scriptContent), 0o755); err != nil {
		return fmt.Errorf("write script: %w", err)
	}

	sp := settingsPath()
	settingsBytes, err := os.ReadFile(sp)
	if err != nil {
		if os.IsNotExist(err) {
			settingsBytes = []byte("{}")
		} else {
			return fmt.Errorf("read %s: %w", sp, err)
		}
	}

	var settings map[string]any
	if err := json.Unmarshal(settingsBytes, &settings); err != nil {
		return fmt.Errorf("parse %s: %w", sp, err)
	}
	if settings == nil {
		settings = map[string]any{}
	}

	if existing, ok := settings["statusLine"]; ok {
		// Save the prior value so Uninstall can restore it. Skip if the
		// existing entry already points to our script (idempotent install).
		if !pointsToCtui(existing) {
			data, _ := json.MarshalIndent(existing, "", "  ")
			_ = os.MkdirAll(filepath.Dir(backupPath()), 0o755)
			if err := os.WriteFile(backupPath(), data, 0o644); err != nil {
				return fmt.Errorf("write backup: %w", err)
			}
		}
	}

	settings["statusLine"] = map[string]any{
		"type":    "command",
		"command": p,
	}

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sp), 0o755); err != nil {
		return err
	}
	return os.WriteFile(sp, out, 0o644)
}

// Uninstall removes the claudio statusLine from settings.json. If a backup of
// the previous statusLine value exists, it's restored; otherwise the
// statusLine key is deleted entirely. The script file is left on disk
// (harmless and avoids cycling permissions if the user reinstalls).
func Uninstall() error {
	sp := settingsPath()
	settingsBytes, err := os.ReadFile(sp)
	if err != nil {
		return fmt.Errorf("read %s: %w", sp, err)
	}
	var settings map[string]any
	if err := json.Unmarshal(settingsBytes, &settings); err != nil {
		return fmt.Errorf("parse %s: %w", sp, err)
	}

	if backupBytes, err := os.ReadFile(backupPath()); err == nil {
		var prev any
		if err := json.Unmarshal(backupBytes, &prev); err == nil {
			settings["statusLine"] = prev
		}
	} else {
		delete(settings, "statusLine")
	}

	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(sp, out, 0o644)
}

// IsInstalled reports whether the current settings.json points the
// statusLine at our script.
func IsInstalled() bool {
	sp := settingsPath()
	settingsBytes, err := os.ReadFile(sp)
	if err != nil {
		return false
	}
	var settings map[string]any
	if err := json.Unmarshal(settingsBytes, &settings); err != nil {
		return false
	}
	return pointsToCtui(settings["statusLine"])
}

func pointsToCtui(entry any) bool {
	m, ok := entry.(map[string]any)
	if !ok {
		return false
	}
	cmd, _ := m["command"].(string)
	return cmd == ScriptPath()
}

// ReadData reads the latest cached statusline JSON and returns parsed
// Data along with the file mtime. Convenience alias for ReadLatest.
func ReadData() (*Data, time.Time, error) {
	return ReadLatest()
}

// ReadLatest returns the most recently updated per-session cache. Used by
// the banner for account-global rate-limit percentages without needing to
// know which session produced the most recent render. Falls back to the
// legacy global cache file if no per-session caches exist.
func ReadLatest() (*Data, time.Time, error) {
	dir := SessionsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return readLegacyGlobal()
	}
	var newestPath string
	var newestMTime time.Time
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".json" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if newestPath == "" || info.ModTime().After(newestMTime) {
			newestPath = filepath.Join(dir, e.Name())
			newestMTime = info.ModTime()
		}
	}
	if newestPath == "" {
		return readLegacyGlobal()
	}
	raw, err := os.ReadFile(newestPath)
	if err != nil {
		return nil, time.Time{}, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, time.Time{}, err
	}
	return &d, newestMTime, nil
}

// ReadDataForSession returns the cached statusline data for a specific
// Claude session, or an error if there's no cache for that session.
func ReadDataForSession(sessionID string) (*Data, time.Time, error) {
	if sessionID == "" {
		return nil, time.Time{}, errors.New("session id is required")
	}
	p := filepath.Join(SessionsDir(), sessionID+".json")
	fi, err := os.Stat(p)
	if err != nil {
		return nil, time.Time{}, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, time.Time{}, err
	}
	return &d, fi.ModTime(), nil
}

// ReadAllSessions loads every per-session cache file under SessionsDir
// and returns a map keyed by session UUID. Called once per claudio refresh so
// the table render is O(1) per row instead of stat+read per session.
func ReadAllSessions() map[string]*Data {
	out := map[string]*Data{}
	entries, err := os.ReadDir(SessionsDir())
	if err != nil {
		return out
	}
	for _, e := range entries {
		name := e.Name()
		if filepath.Ext(name) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(SessionsDir(), name))
		if err != nil {
			continue
		}
		var d Data
		if err := json.Unmarshal(raw, &d); err != nil {
			continue
		}
		id := name[:len(name)-len(".json")]
		out[id] = &d
	}
	return out
}

func readLegacyGlobal() (*Data, time.Time, error) {
	p := CachePath()
	fi, err := os.Stat(p)
	if err != nil {
		return nil, time.Time{}, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, time.Time{}, err
	}
	return &d, fi.ModTime(), nil
}

// ErrNotInstalled signals callers that claudio is not wired into Claude's
// statusline yet — used by `claudio statusline status` to differentiate
// missing-cache from missing-install.
var ErrNotInstalled = errors.New("claudio statusline is not installed")
