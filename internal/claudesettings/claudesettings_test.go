package claudesettings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

func TestLoadMissingFileIsEmpty(t *testing.T) {
	testkit.Home(t)
	s, err := Load()
	if err != nil || len(s) != 0 {
		t.Fatalf("Load on missing file = %v, %v; want empty, nil", s, err)
	}
}

func TestRoundTripKeepsUnknownKeys(t *testing.T) {
	home := testkit.Home(t)
	p := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := `{"model":"opus","permissions":{"allow":["Bash(ls)"]},"env":{"A":"1"}}`
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	s["statusLine"] = map[string]any{"type": "command", "command": "/x"}
	if err := Save(s); err != nil {
		t.Fatal(err)
	}

	back, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if back["model"] != "opus" || back.Object("env")["A"] != "1" || back.Object("permissions") == nil {
		t.Errorf("unknown keys lost: %v", back)
	}
	if back.Object("statusLine")["command"] != "/x" {
		t.Errorf("new key not written: %v", back)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600 preserved", fi.Mode().Perm())
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".settings-*")); len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestLoadRejectsInvalidJSON(t *testing.T) {
	home := testkit.Home(t)
	p := filepath.Join(home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(`{not json`), 0o644)
	if _, err := Load(); err == nil {
		t.Fatal("invalid JSON: want an error so callers never overwrite a file they could not read")
	}
}

func TestEnvOverride(t *testing.T) {
	testkit.Home(t)
	p := filepath.Join(t.TempDir(), "custom.json")
	t.Setenv("CLAUDE_SETTINGS", p)
	if Path() != p {
		t.Fatalf("Path() = %q, want %q", Path(), p)
	}
}
