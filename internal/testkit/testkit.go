// Package testkit holds helpers shared by tests across packages: an
// isolated home directory, the transcript fixtures and golden-file
// comparison. It must only be imported from _test.go files.
package testkit

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files instead of comparing")

// RepoRoot returns the absolute path of the repository root.
func RepoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// FixturesRoot is the read-only Claude projects root under testdata.
func FixturesRoot() string {
	return filepath.Join(RepoRoot(), "testdata", "claude", "projects")
}

// Home points HOME and every XDG base dir at a fresh temp directory and
// clears the claudio / Claude overrides, so the test cannot touch real user
// data. Returns the fake home.
func Home(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	for _, k := range []string{"CLAUDIO_CONFIG", "CLAUDIO_PROJECTS_ROOT", "CLAUDIO_BACKLOG", "CLAUDIO_TERMINAL", "CLAUDE_SETTINGS"} {
		t.Setenv(k, "")
	}
	return home
}

// HomeWithFixtures is Home plus a writable copy of the transcript fixtures
// at <home>/.claude/projects. Use it when the test mutates transcripts.
func HomeWithFixtures(t *testing.T) string {
	t.Helper()
	home := Home(t)
	dst := filepath.Join(home, ".claude", "projects")
	src := FixturesRoot()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
	if err != nil {
		t.Fatalf("copy fixtures: %v", err)
	}
	return home
}

// Golden compares got against testdata/<name> in the calling package's
// directory. With -update it rewrites the file instead.
func Golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v (run with -update to create it)", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from golden.\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// GoldenJSON marshals v with indentation and compares it with Golden.
func GoldenJSON(t *testing.T, name string, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	Golden(t, name, append(b, '\n'))
}
