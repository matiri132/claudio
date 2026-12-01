package commands

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

func names(cs []Command) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestLoadMissingAndTemplate(t *testing.T) {
	testkit.Home(t)
	cs, err := Load()
	if err != nil || len(cs) != 0 {
		t.Fatalf("missing file: %v, %v", cs, err)
	}
	if err := EnsureFile(); err != nil {
		t.Fatal(err)
	}
	// The template is all comments: it must parse to nothing.
	cs, err = Load()
	if err != nil || len(cs) != 0 {
		t.Fatalf("template: %v, %v", cs, err)
	}
	if fi, _ := os.Stat(Path()); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	// EnsureFile never overwrites.
	_ = os.WriteFile(Path(), []byte("# mine\n"), 0o600)
	_ = EnsureFile()
	if data, _ := os.ReadFile(Path()); string(data) != "# mine\n" {
		t.Error("EnsureFile overwrote an existing file")
	}
}

func TestLoadAndFor(t *testing.T) {
	home := testkit.Home(t)
	_ = os.MkdirAll(filepath.Dir(Path()), 0o755)
	content := `
[[command]]
name = "sso"
run = "aws sso login"

[[command]]
name = "plan"
run = "terraform plan"
project = "/work/acme"

[[command]]
name = "deep"
run = "make deep"
project = "/work/acme/infra"

[[command]]
name = "home scoped"
run = "ls"
project = "~/notes"

[[command]]
name = "broken, no run"

[[command]]
name = "other"
run = "true"
project = "/work/acme-other"
`
	if err := os.WriteFile(Path(), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := names(all); !reflect.DeepEqual(got, []string{"sso", "plan", "deep", "home scoped", "other"}) {
		t.Fatalf("loaded %v", got)
	}
	cases := []struct {
		dir  string
		want []string
	}{
		{"/work/acme", []string{"plan", "sso"}},
		{"/work/acme/infra/modules", []string{"deep", "plan", "sso"}}, // most specific first
		{"/work/acme-other", []string{"other", "sso"}},               // a sibling with a common prefix is not inside
		{"/elsewhere", []string{"sso"}},
		{filepath.Join(home, "notes", "x"), []string{"home scoped", "sso"}},
		{"", []string{"sso"}},
	}
	for _, c := range cases {
		if got := names(For(all, c.dir)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("For(%q) = %v, want %v", c.dir, got, c.want)
		}
	}
}

func TestLoadRejectsInvalidTOML(t *testing.T) {
	testkit.Home(t)
	_ = os.MkdirAll(filepath.Dir(Path()), 0o755)
	_ = os.WriteFile(Path(), []byte("[[command]\nname = "), 0o600)
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "commands.toml") {
		t.Errorf("invalid TOML: err = %v, want one that names the file", err)
	}
}

func TestAddKeepsFileAndRoundTrips(t *testing.T) {
	testkit.Home(t)
	_ = os.MkdirAll(filepath.Dir(Path()), 0o755)
	_ = os.WriteFile(Path(), []byte("# my notes\n\n[[command]]\nname = \"a\"\nrun = \"true\"\n"), 0o600)

	tricky := Command{Name: `say "hi"`, Run: `echo "a\b" 'c' $HOME | tr -d '\t'`, Project: "/work/it's"}
	if err := Add(tricky); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(Path())
	if !strings.HasPrefix(string(data), "# my notes\n") {
		t.Error("existing content and comments were not preserved")
	}
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[1] != tricky {
		t.Errorf("round trip: %+v, want %+v", all, tricky)
	}

	if err := Add(tricky); err == nil {
		t.Error("duplicate name in the same scope accepted")
	}
	if err := Add(Command{Name: `say "hi"`, Run: "true"}); err != nil {
		t.Errorf("same name in another scope rejected: %v", err)
	}
	for _, bad := range []Command{{Name: "", Run: "x"}, {Name: "x", Run: " "}, {Name: "x", Run: "a\nb"}} {
		if err := Add(bad); err == nil {
			t.Errorf("Add(%+v) accepted", bad)
		}
	}
}

func TestAddCreatesFile(t *testing.T) {
	testkit.Home(t)
	if err := Add(Command{Name: "t", Run: "make test"}); err != nil {
		t.Fatal(err)
	}
	all, _ := Load()
	if len(all) != 1 || all[0].Run != "make test" {
		t.Errorf("after Add on a missing file: %+v", all)
	}
}

// The script is executed by a real shell; quoting must hold.
func TestScriptRunsInDirThroughTheShell(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's a dir")
	_ = os.Mkdir(dir, 0o755)
	out := filepath.Join(t.TempDir(), "out.txt")
	c := Command{Name: "x", Run: `printf '%s|%s' "$PWD" "$CLAUDIO_TEST_VAR" > '` + out + `'`}

	cmd := exec.Command("sh", "-c", Script(c, dir))
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh", "CLAUDIO_TEST_VAR=from env")
	cmd.Stdin = strings.NewReader("\n") // the Enter that closes it
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script failed: %v\n%s", err, b)
	}
	got, _ := os.ReadFile(out)
	if string(got) != dir+"|from env" {
		t.Errorf("ran with %q, want cwd and the environment variable expanded", got)
	}

	fail := exec.Command("sh", "-c", Script(Command{Run: "exit 7"}, dir))
	fail.Env = append(os.Environ(), "SHELL=/bin/sh")
	fail.Stdin = strings.NewReader("\n")
	b, err := fail.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 7 || !strings.Contains(string(b), "[exit 7]") {
		t.Errorf("failing command: err=%v out=%q", err, b)
	}
}
