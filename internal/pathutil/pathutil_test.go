package pathutil

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDirsHonorXDG(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	for got, want := range map[string]string{
		ConfigDir(): "/home/u/.config/claudio",
		CacheDir():  "/home/u/.cache/claudio",
		DataDir():   "/home/u/.local/share/claudio",
		ClaudeDir(): "/home/u/.claude",
	} {
		if got != want {
			t.Errorf("default dir = %q, want %q", got, want)
		}
	}

	t.Setenv("XDG_CONFIG_HOME", "/x/cfg")
	t.Setenv("XDG_CACHE_HOME", "/x/cache")
	t.Setenv("XDG_DATA_HOME", "/x/data")
	for got, want := range map[string]string{
		ConfigDir(): "/x/cfg/claudio",
		CacheDir():  "/x/cache/claudio",
		DataDir():   "/x/data/claudio",
	} {
		if got != want {
			t.Errorf("XDG dir = %q, want %q", got, want)
		}
	}
}

// Isolation of scripts/try.sh and of every test that sets HOME depends on
// all path lookups going through this package. A direct os.UserHomeDir or
// XDG lookup elsewhere would silently read or write the real user data.
func TestNoDirectHomeLookups(t *testing.T) {
	root := filepath.Join("..", "..")
	forbidden := regexp.MustCompile(`os\.UserHomeDir\(|os\.UserConfigDir\(|os\.UserCacheDir\(|Getenv\("(HOME|XDG_(CONFIG|CACHE|DATA|STATE)_HOME|XDG_RUNTIME_DIR)"\)`)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == ".git" || name == "testdata" || name == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.Contains(path, filepath.Join("internal", "pathutil")) {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if forbidden.MatchString(line) {
				t.Errorf("%s:%d resolves a home/XDG path directly; use internal/pathutil", path, i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
