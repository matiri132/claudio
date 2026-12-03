package statusline

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

// runScript feeds the real status line script a Claude payload, with the
// cache directory of a fake home, and returns what it prints.
func runScript(t *testing.T, label string) string {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed")
	}
	home := testkit.Home(t)
	script := filepath.Join(t.TempDir(), "statusline.sh")
	if err := os.WriteFile(script, []byte(scriptContent), 0o755); err != nil {
		t.Fatal(err)
	}
	if label != "" {
		dir := filepath.Join(home, ".cache", "claudio", "labels")
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "s1.json"), []byte(label), 0o644)
	}
	cmd := exec.Command("bash", script)
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, ".cache"))
	cmd.Stdin = strings.NewReader(`{"session_id":"s1","cwd":"/w/acme","model":{"display_name":"Opus"}}`)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("script failed: %v\n%s", err, out)
	}
	return string(out)
}

func TestStatusLineBadge(t *testing.T) {
	out := runScript(t, `{"badge":"ACME · ACME-118","bg":"#7aa2f7","fg":"#1a1b26"}`)
	want := "\x1b[48;2;122;162;247m\x1b[38;2;26;27;38m\x1b[1m ACME · ACME-118 \x1b[0m "
	if !strings.HasPrefix(out, want) {
		t.Errorf("badge missing or wrong:\n got %q\nwant prefix %q", out, want)
	}
	if !strings.Contains(out, "[Opus]") {
		t.Errorf("the rest of the line is gone: %q", out)
	}
}

func TestStatusLineWithoutOrWithBadLabel(t *testing.T) {
	plain := runScript(t, "")
	if strings.Contains(plain, "48;2;") {
		t.Errorf("badge without a label file: %q", plain)
	}
	for _, bad := range []string{
		`{"badge":"X","bg":"red","fg":"#ffffff"}`,
		`{"badge":"X","bg":"#7aa2f7"}`,
		`not json`,
		`{"badge":"","bg":"#7aa2f7","fg":"#ffffff"}`,
	} {
		if out := runScript(t, bad); strings.Contains(out, "48;2;") {
			t.Errorf("label %s produced a badge: %q", bad, out)
		}
	}
	// Control characters in the badge text cannot reach the terminal.
	out := runScript(t, `{"badge":"A\u001b]0;evil\u0007B","bg":"#7aa2f7","fg":"#1a1b26"}`)
	if strings.Contains(out, "]0;evil\x07") || !strings.Contains(out, " A]0;evilB ") {
		t.Errorf("control characters not stripped: %q", out)
	}
}
