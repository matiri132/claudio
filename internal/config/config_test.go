package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutosaveEvery(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"":      DefaultAutosave,
		"off":   0,
		"OFF":   0,
		"0":     0,
		"5m":    5 * time.Minute,
		" 90s ": 90 * time.Second,
		"2s":    minAutosave,
		"soon":  DefaultAutosave,
		"-1m":   DefaultAutosave,
	} {
		if got := (BoardsConfig{Autosave: in}).AutosaveEvery(); got != want {
			t.Errorf("AutosaveEvery(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseSpan(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"":      0,
		"0":     0,
		"off":   0,
		"90m":   90 * time.Minute,
		"12h":   12 * time.Hour,
		"3d":    72 * time.Hour,
		"1w":    7 * 24 * time.Hour,
		"1d12h": 36 * time.Hour,
		"7":     7 * 24 * time.Hour,
		" 2D ":  48 * time.Hour,
	} {
		if got, err := ParseSpan(in); err != nil || got != want {
			t.Errorf("ParseSpan(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"3 days", "d", "-1d", "3x"} {
		if _, err := ParseSpan(in); err == nil {
			t.Errorf("ParseSpan(%q) accepted", in)
		}
	}
}

func TestActivityDefaultsAndToggles(t *testing.T) {
	no := false
	for _, c := range []struct {
		cfg          ActivityConfig
		closed, open time.Duration
		starredShown bool
	}{
		{ActivityConfig{}, DefaultClosedIdle, 0, true},
		{ActivityConfig{ClosedIdle: "12h", OpenIdle: "7d"}, 12 * time.Hour, 7 * 24 * time.Hour, true},
		{ActivityConfig{ClosedIdle: "0"}, 0, 0, true},
		{ActivityConfig{ClosedIdle: "nonsense", OpenIdle: "nonsense"}, DefaultClosedIdle, 0, true},
		{ActivityConfig{ClosedIdle: "5d", ShowClosed: &no, ShowStarred: &no}, 0, 0, false},
	} {
		if got := c.cfg.ClosedFor(); got != c.closed {
			t.Errorf("%+v ClosedFor = %v, want %v", c.cfg, got, c.closed)
		}
		if got := c.cfg.OpenIdleAfter(); got != c.open {
			t.Errorf("%+v OpenIdleAfter = %v, want %v", c.cfg, got, c.open)
		}
		if got := c.cfg.StarredShown(); got != c.starredShown {
			t.Errorf("%+v StarredShown = %v, want %v", c.cfg, got, c.starredShown)
		}
	}
}

// A config file sets the [activity] keys.
func TestActivityFromTOML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("CLAUDIO_CONFIG", path)
	body := "[activity]\nclosed_idle = \"12h\"\nopen_idle = \"2w\"\nshow_starred = false\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Activity.ClosedFor() != 12*time.Hour || c.Activity.OpenIdleAfter() != 14*24*time.Hour || c.Activity.StarredShown() {
		t.Errorf("activity = %+v", c.Activity)
	}
}

func TestBoardsConfig(t *testing.T) {
	for in, want := range map[int]int{0: DefaultMinSessions, -1: DefaultMinSessions, 1: 1, 4: 4} {
		if got := (BoardsConfig{MinSessions: in}).MinSessionsForBoard(); got != want {
			t.Errorf("min_sessions %d = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[string]time.Duration{
		"": DefaultAutoExpire, "0": 0, "never": 0, "12h": 12 * time.Hour, "7": 7 * 24 * time.Hour,
		"1w": 7 * 24 * time.Hour, "soon": DefaultAutoExpire,
	} {
		if got := (BoardsConfig{AutoExpire: in}).AutoExpireAfter(); got != want {
			t.Errorf("auto_expire %q = %v, want %v", in, got, want)
		}
	}
}
