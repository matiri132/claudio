package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChannelOf(t *testing.T) {
	for v, want := range map[string]Channel{
		"v2.1.0": Release, "v2.1.0-rc.1": Release,
		"v2.1.0-15-g4173019": Main, "v2.1.0-15-g4173019-dirty": Main, "4173019": Main, "dev": Main, "": Main,
	} {
		if got := ChannelOf(v); got != want {
			t.Errorf("ChannelOf(%q) = %s, want %s", v, got, want)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b      string
		newer, ok bool
	}{
		{"v2.1.0", "v2.0.9", true, true},
		{"v2.10.0", "v2.9.0", true, true},
		{"v2.1.0", "v2.1.0-rc.3", true, true},
		{"v2.1.0-rc.2", "v2.1.0-rc.1", true, true},
		{"v2.1.0-rc.1", "v2.1.0", false, true},
		{"v2.1.0", "v2.1.0", false, true},
		{"dev", "v2.1.0", false, false},
	} {
		if newer, ok := Newer(c.a, c.b); newer != c.newer || ok != c.ok {
			t.Errorf("Newer(%s, %s) = %v %v, want %v %v", c.a, c.b, newer, ok, c.newer, c.ok)
		}
	}
	if got := describeBase("v2.1.0-15-g4173019-dirty"); got != "v2.1.0" {
		t.Errorf("describeBase = %q", got)
	}
	for v, want := range map[string]string{"v2.1.0-15-g4173019": "4173019", "4173019-dirty": "4173019", "v2.1.0": "", "dev": ""} {
		if got := describeHash(v); got != want {
			t.Errorf("describeHash(%q) = %q, want %q", v, got, want)
		}
	}
}

// fakeBinary is a script that answers --version like a claudio built as
// version, and init with a line that says it ran.
func fakeBinary(version string) []byte {
	return []byte("#!/bin/sh\nif [ \"$1\" = init ]; then echo \"init by " + version + "\"; exit 0; fi\necho \"claudio " + version + "\"\n")
}

// installed puts a current binary in a temporary bin directory.
func installed(t *testing.T, version string) *Updater {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "bin", "claudio")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, fakeBinary(version), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Updater{
		Current: version, Target: target, Repo: "o/claudio", GitURL: "https://example.invalid/claudio.git",
		CacheDir: filepath.Join(dir, "cache"),
		Arch:     "amd64", HTTP: http.DefaultClient, Out: &bytes.Buffer{}, Run: runCommand,
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
	}
}

func out(u *Updater) string { return u.Out.(*bytes.Buffer).String() }

func runs(t *testing.T, path, want string) {
	t.Helper()
	got, err := runCommand(context.Background(), "", nil, path, "--version")
	if err != nil || strings.TrimSpace(got) != "claudio "+want {
		t.Errorf("%s --version = %q, %v; want claudio %s", path, got, err, want)
	}
}

// releaseServer serves a latest release tag with its binary and sums;
// sums may be replaced to break them.
func releaseServer(t *testing.T, tag string, bin []byte, sums string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/claudio/releases/latest":
			if r.Header.Get("User-Agent") == "" {
				http.Error(w, "no user agent", http.StatusForbidden)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "assets": []map[string]string{
				{"name": "claudio-linux-amd64", "browser_download_url": srv.URL + "/dl/bin"},
				{"name": "SHA256SUMS", "browser_download_url": srv.URL + "/dl/sums"},
			}})
		case "/dl/bin":
			_, _ = w.Write(bin)
		case "/dl/sums":
			fmt.Fprint(w, sums)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func sumsOf(bin []byte) string {
	h := sha256.Sum256(bin)
	return hex.EncodeToString(h[:]) + "  claudio-linux-amd64\n0000  claudio-linux-arm64\n"
}

func TestUpdateFromRelease(t *testing.T) {
	bin := fakeBinary("v2.2.0")
	u := installed(t, "v2.1.0")
	u.API = releaseServer(t, "v2.2.0", bin, sumsOf(bin)).URL

	if err := u.Update(context.Background(), Options{Check: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out(u), "release v2.2.0 is available; run claudio update\n") {
		t.Errorf("--check said %q", out(u))
	}
	runs(t, u.Target, "v2.1.0")

	if err := u.Update(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	runs(t, u.Target, "v2.2.0")
	runs(t, filepath.Join(u.CacheDir, "claudio.prev"), "v2.1.0")
	if !strings.Contains(out(u), "v2.1.0 → v2.2.0 (release)\n  init by v2.2.0\n") {
		t.Errorf("output = %q", out(u))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(u.Target), ".claudio-update-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A download that does not match SHA256SUMS, or a binary that does not
// answer as the version it claims, changes nothing.
func TestUpdateFromReleaseRefusesABadBinary(t *testing.T) {
	bin := fakeBinary("v2.2.0")
	for name, c := range map[string]struct {
		bin  []byte
		sums string
		want string
	}{
		"tampered":     {bin, sumsOf([]byte("something else")), "does not match its SHA256SUMS"},
		"wrong answer": {fakeBinary("v2.1.9"), sumsOf(fakeBinary("v2.1.9")), "does not run as expected"},
		"no entry":     {bin, "abcd  other-file\n", "no entry for claudio-linux-amd64"},
	} {
		t.Run(name, func(t *testing.T) {
			u := installed(t, "v2.1.0")
			u.API = releaseServer(t, "v2.2.0", c.bin, c.sums).URL
			err := u.Update(context.Background(), Options{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			runs(t, u.Target, "v2.1.0")
		})
	}
}

// The same release, or a build from source past it, is not replaced by
// it unless forced.
func TestUpdateFromReleaseNeverGoesBack(t *testing.T) {
	bin := fakeBinary("v2.1.0")
	for _, current := range []string{"v2.1.0", "v2.2.0-rc.1", "v2.1.0-15-g4173019"} {
		u := installed(t, current)
		u.API = releaseServer(t, "v2.1.0", bin, sumsOf(bin)).URL
		if err := u.Update(context.Background(), Options{Channel: Release}); err != nil {
			t.Fatal(err)
		}
		runs(t, u.Target, current)
		if err := u.Update(context.Background(), Options{Channel: Release, Force: true}); err != nil {
			t.Fatal(err)
		}
		runs(t, u.Target, "v2.1.0")
	}
}

// A binary a package manager installed is left to it.
func TestUpdateRefusesManagedBinaries(t *testing.T) {
	u := installed(t, "v2.1.0")
	u.Target = "/usr/bin/claudio"
	if err := u.Update(context.Background(), Options{}); !errors.Is(err, ErrManaged) {
		t.Fatalf("err = %v, want ErrManaged", err)
	}
}

// fakeSource stands in for git and go: describe answers version, and go
// build writes a binary that answers as built.
type fakeSource struct {
	version string
	calls   []string
}

func (f *fakeSource) run(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	if name != "git" && name != "go" {
		return runCommand(ctx, dir, env, name, args...)
	}
	f.calls = append(f.calls, strings.TrimSpace(strings.Join(append(env, append([]string{name}, args...)...), " ")))
	switch {
	case name == "git" && args[0] == "clone":
		return "", os.MkdirAll(filepath.Join(args[len(args)-1], ".git"), 0o755)
	case name == "git" && args[0] == "describe":
		return f.version + "\n", nil
	case name == "git" && args[0] == "ls-remote":
		return "abc1234def5678\trefs/heads/main\n", nil
	case name == "go":
		var o, ver string
		for i, a := range args {
			if a == "-o" {
				o = args[i+1]
			}
			if strings.HasPrefix(a, "-s -w -X main.version=") {
				ver = strings.TrimPrefix(a, "-s -w -X main.version=")
			}
		}
		return "", os.WriteFile(o, fakeBinary(ver), 0o755)
	}
	return "", nil
}

func TestUpdateFromMain(t *testing.T) {
	u := installed(t, "v2.1.0-15-g4173019")
	f := &fakeSource{version: "v2.1.0-20-gabc1234"}
	u.Run = f.run

	if err := u.Update(context.Background(), Options{Check: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out(u), "main is at abc1234; run claudio update\n") {
		t.Errorf("--check said %q", out(u))
	}

	if err := u.Update(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	runs(t, u.Target, "v2.1.0-20-gabc1234")
	joined := strings.Join(f.calls, "\n")
	for _, w := range []string{"git clone --quiet", "git checkout --quiet --force --detach origin/main", "git describe --tags --always",
		"CGO_ENABLED=0 go build -trimpath -ldflags -s -w -X main.version=v2.1.0-20-gabc1234 -o"} {
		if !strings.Contains(joined, w) {
			t.Errorf("no %q in:\n%s", w, joined)
		}
	}

	// A second run fetches instead of cloning, and stops when main has
	// not moved.
	f.calls = nil
	u.Current = "v2.1.0-20-gabc1234"
	if err := u.Update(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(f.calls, "\n"); strings.Contains(joined, "clone") || !strings.Contains(joined, "git fetch --quiet --tags --force origin") || strings.Contains(joined, "go build") {
		t.Errorf("second run:\n%s", joined)
	}
	if !strings.Contains(out(u), "is up to date with main") {
		t.Errorf("output = %q", out(u))
	}
}

func TestUpdateFromMainNeedsGitAndGo(t *testing.T) {
	u := installed(t, "dev")
	u.LookPath = func(name string) (string, error) {
		if name == "go" {
			return "", errors.New("not found")
		}
		return "/usr/bin/" + name, nil
	}
	err := u.Update(context.Background(), Options{})
	if err == nil || !strings.Contains(err.Error(), "needs go") || !strings.Contains(err.Error(), "--release") {
		t.Fatalf("err = %v", err)
	}
	runs(t, u.Target, "dev")
}
