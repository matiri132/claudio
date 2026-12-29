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

	"github.com/matiri132/claudio/internal/claudesettings"
	"github.com/matiri132/claudio/internal/pathutil"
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
	// Cost is per session: what the session has cost so far, as Claude
	// Code computes it. Absent from older Claude Code versions.
	Cost *struct {
		TotalCostUSD float64 `json:"total_cost_usd"`
	} `json:"cost"`
	Model struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
}

// ScriptPath is where claudio's statusline script lives on disk after install.
// Lives under $XDG_DATA_HOME so the user's $XDG_CONFIG_HOME stays editable.
func ScriptPath() string {
	return filepath.Join(pathutil.DataDir(), "statusline.sh")
}

// cacheBase returns the parent directory under XDG_CACHE_HOME that holds
// claudio's per-session statusline caches.
func cacheBase() string {
	return pathutil.CacheDir()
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
	return filepath.Join(pathutil.ConfigDir(), "statusline-backup.json")
}

// RefreshScript rewrites the installed script with this version's content,
// without touching Claude's settings. Used by `claudio init` so an upgrade
// takes effect without reinstalling.
func RefreshScript() error {
	path := InstalledPath()
	if path == "" {
		path = ScriptPath()
	}
	return os.WriteFile(path, []byte(scriptContent), 0o755)
}

// InstalledPath is the claudio status line script Claude's settings point
// to, or "" when the status line is not claudio's. It is read from the
// settings rather than computed: the script lives under $XDG_DATA_HOME,
// and a claudio started without that variable (another shell, a cron job)
// computes a different directory for the same installation.
func InstalledPath() string {
	settings, err := claudesettings.Load()
	if err != nil {
		return ""
	}
	return claudioScript(settings["statusLine"])
}

// claudioScript returns the script path of a statusLine entry that runs
// claudio's script, wherever it was installed.
func claudioScript(entry any) string {
	m, ok := entry.(map[string]any)
	if !ok {
		return ""
	}
	cmd, _ := m["command"].(string)
	if cmd == ScriptPath() || (filepath.Base(cmd) == "statusline.sh" && filepath.Base(filepath.Dir(cmd)) == "claudio") {
		return cmd
	}
	return ""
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

	settings, err := claudesettings.Load()
	if err != nil {
		return err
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

	return claudesettings.Save(settings)
}

// Uninstall removes the claudio statusLine from settings.json. If a backup of
// the previous statusLine value exists, it's restored; otherwise the
// statusLine key is deleted entirely. The script file is left on disk
// (harmless and avoids cycling permissions if the user reinstalls).
func Uninstall() error {
	if _, err := os.Stat(claudesettings.Path()); err != nil {
		return fmt.Errorf("read %s: %w", claudesettings.Path(), err)
	}
	settings, err := claudesettings.Load()
	if err != nil {
		return err
	}

	if backupBytes, err := os.ReadFile(backupPath()); err == nil {
		var prev any
		if err := json.Unmarshal(backupBytes, &prev); err == nil {
			settings["statusLine"] = prev
		}
	} else {
		delete(settings, "statusLine")
	}

	return claudesettings.Save(settings)
}

// IsInstalled reports whether the current settings.json points the
// statusLine at our script.
func IsInstalled() bool {
	settings, err := claudesettings.Load()
	if err != nil {
		return false
	}
	return pointsToCtui(settings["statusLine"])
}

func pointsToCtui(entry any) bool { return claudioScript(entry) != "" }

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
