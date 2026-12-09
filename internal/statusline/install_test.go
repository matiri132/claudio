package statusline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/matiri132/claudio/internal/claudesettings"
	"github.com/matiri132/claudio/internal/testkit"
)

func readSettings(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(claudesettings.Path())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// Install must take over statusLine, keep everything else, remember the
// previous value, and Uninstall must put that value back.
func TestInstallUninstallRoundTrip(t *testing.T) {
	home := testkit.Home(t)
	p := filepath.Join(home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	orig := `{"model":"opus","statusLine":{"type":"command","command":"/usr/bin/mine"}}`
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	if IsInstalled() {
		t.Fatal("IsInstalled before Install")
	}

	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if !IsInstalled() {
		t.Fatal("not installed after Install")
	}
	s := readSettings(t)
	if s["model"] != "opus" {
		t.Errorf("unrelated key lost: %v", s)
	}
	if cmd := s["statusLine"].(map[string]any)["command"]; cmd != ScriptPath() {
		t.Errorf("statusLine.command = %v, want %s", cmd, ScriptPath())
	}
	if fi, err := os.Stat(ScriptPath()); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("script missing or not executable: %v", err)
	}

	// Installing twice must not overwrite the backup with our own entry.
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(); err != nil {
		t.Fatal(err)
	}
	s = readSettings(t)
	if cmd := s["statusLine"].(map[string]any)["command"]; cmd != "/usr/bin/mine" {
		t.Errorf("after Uninstall statusLine.command = %v, want the original", cmd)
	}
	if IsInstalled() {
		t.Error("still installed after Uninstall")
	}
}

func TestInstallWithoutSettingsFile(t *testing.T) {
	testkit.Home(t)
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	if !IsInstalled() {
		t.Fatal("not installed")
	}
	if err := Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, has := readSettings(t)["statusLine"]; has {
		t.Error("statusLine should be removed when there was no previous value")
	}
}

// An installation made with XDG_DATA_HOME set must be recognised, and
// refreshed in place, by a claudio that runs without it.
func TestInstallationFoundFromAnotherDataDir(t *testing.T) {
	home := testkit.Home(t)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".config"))
	if err := Install(); err != nil {
		t.Fatal(err)
	}
	installed := ScriptPath()

	t.Setenv("XDG_DATA_HOME", "")
	if ScriptPath() == installed {
		t.Fatal("test setup: both data dirs resolve to the same path")
	}
	if !IsInstalled() || InstalledPath() != installed {
		t.Fatalf("installation not recognised: IsInstalled=%v InstalledPath=%q", IsInstalled(), InstalledPath())
	}
	_ = os.WriteFile(installed, []byte("old"), 0o755)
	if err := RefreshScript(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(installed); string(b) != scriptContent {
		t.Error("the installed script was not refreshed")
	}
	if _, err := os.Stat(ScriptPath()); err == nil {
		t.Error("a second copy was written where the current environment points")
	}
	// A foreign status line is still not claudio's.
	s, _ := claudesettings.Load()
	s["statusLine"] = map[string]any{"type": "command", "command": "/usr/bin/statusline.sh"}
	_ = claudesettings.Save(s)
	if IsInstalled() {
		t.Error("someone else's statusline.sh taken as claudio's")
	}
}
