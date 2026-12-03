package launch

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/config"
)

func TestArgs(t *testing.T) {
	cfg := config.Default()
	cases := []struct {
		name string
		o    Options
		want []string
	}{
		{"resume", Options{SessionID: "abc"}, []string{"--resume", "abc"}},
		{"resume with prompt", Options{SessionID: "abc", InitialPrompt: "go on"}, []string{"--resume", "abc", "go on"}},
		{"new with id and name", Options{NewSessionID: "u-1", Name: "ACME-1 fix"}, []string{"--session-id", "u-1", "--name", "ACME-1 fix"}},
		{"new with prompt", Options{NewSessionID: "u-1", InitialPrompt: "/init a b"}, []string{"--session-id", "u-1", "/init a b"}},
		{"resume wins over new id", Options{SessionID: "abc", NewSessionID: "u-1", Name: "x"}, []string{"--resume", "abc"}},
		{"bare", Options{}, nil},
	}
	for _, c := range cases {
		if got := Args(cfg, c.o); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Args = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCleanEnv(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"CLAUDECODE=1",
		"CLAUDE_CODE_CHILD_SESSION=1",
		"CLAUDE_CODE_USE_BEDROCK=1", // user configuration: must survive
		"EDITOR=vim",
		"CLAUDE_CODE_SESSION_ID=abc",
		"AI_AGENT=claude",
		"CLAUDE_JOB_DIR=/home/u/.claude/jobs/abc",
		"CLAUDE_CODE_CHILD_NOTES_DIR=/tmp/notes",
		"CLAUDE_CODE_CHILD_SOMETHING_NEW=1",
		"CLAUDE_CODE_HOST_SHORT_TEMP_DIRS=1",
	}
	kept, removed := CleanEnv(in)
	wantKept := []string{"PATH=/usr/bin", "CLAUDE_CODE_USE_BEDROCK=1", "EDITOR=vim"}
	wantRemoved := []string{"AI_AGENT", "CLAUDECODE", "CLAUDE_CODE_CHILD_NOTES_DIR", "CLAUDE_CODE_CHILD_SESSION",
		"CLAUDE_CODE_CHILD_SOMETHING_NEW", "CLAUDE_CODE_HOST_SHORT_TEMP_DIRS", "CLAUDE_CODE_SESSION_ID", "CLAUDE_JOB_DIR"}
	if !reflect.DeepEqual(kept, wantKept) {
		t.Errorf("kept = %q, want %q", kept, wantKept)
	}
	if !reflect.DeepEqual(removed, wantRemoved) {
		t.Errorf("removed = %q, want %q", removed, wantRemoved)
	}
}

func TestRunArgsRoundTrip(t *testing.T) {
	cases := []Options{
		{Cwd: "/w", SessionID: "abc"},
		{Cwd: "/w dir/with space", NewSessionID: "u-1", Name: "ACME-1 it's a 'title'", InitialPrompt: "/init --flag-looking text"},
		{Cwd: "/w", SessionID: "abc", WindowTitle: "acme · x [abc]", Title: "ACME-1 nightly ETL"},
		{Cwd: "/w"},
	}
	for _, o := range cases {
		got, dry, err := ParseRunArgs(RunArgs(o)[1:])
		if err != nil || dry || !reflect.DeepEqual(got, o) {
			t.Errorf("round trip of %+v = %+v, dry=%v, err=%v", o, got, dry, err)
		}
	}
}

func TestParseRunArgsErrors(t *testing.T) {
	if _, _, err := ParseRunArgs([]string{"--bogus"}); err == nil {
		t.Error("unknown flag: want an error")
	}
	if _, _, err := ParseRunArgs([]string{"--session"}); err == nil {
		t.Error("flag without value: want an error")
	}
	if _, dry, err := ParseRunArgs([]string{"--dry-run", "--cwd", "/w"}); err != nil || !dry {
		t.Errorf("--dry-run: dry=%v err=%v", dry, err)
	}
}

func TestNewSessionID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id := NewSessionID()
		if !re.MatchString(id) {
			t.Fatalf("NewSessionID() = %q, not a v4 UUID", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestNewPlan(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Claude.Bin = bin

	p, err := NewPlan(cfg, Options{Cwd: dir, SessionID: "abc"}, []string{"PATH=/usr/bin", "CLAUDECODE=1", "SECRET=hunter2"})
	if err != nil {
		t.Fatal(err)
	}
	desc := p.Describe()
	for _, want := range []string{"bin: " + bin, "cwd: " + dir, "arg: --resume", "arg: abc", "env-removed: CLAUDECODE"} {
		if !strings.Contains(desc, want) {
			t.Errorf("Describe() missing %q:\n%s", want, desc)
		}
	}
	if strings.Contains(desc, "hunter2") || strings.Contains(desc, "SECRET") {
		t.Errorf("Describe() leaks the environment:\n%s", desc)
	}

	if _, err := NewPlan(cfg, Options{Cwd: filepath.Join(dir, "missing")}, nil); err == nil {
		t.Error("missing cwd: want an error")
	}
	cfg.Claude.Bin = filepath.Join(dir, "no-such-claude")
	if _, err := NewPlan(cfg, Options{Cwd: dir}, nil); err == nil {
		t.Error("missing binary: want an error")
	}
}

func TestPromptFile(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	cfg := config.Default()
	cfg.Claude.Bin = bin
	pf := filepath.Join(dir, "prompt.txt")
	_ = os.WriteFile(pf, []byte("  first line\nsecond line with 'quotes' and $(id)\n"), 0o600)

	o := Options{Cwd: dir, NewSessionID: "u-1", Name: "ACME-1 x", PromptFile: pf}
	if got, _, err := ParseRunArgs(RunArgs(o)[1:]); err != nil || got.PromptFile != pf {
		t.Fatalf("round trip lost the prompt file: %+v %v", got, err)
	}
	p, err := NewPlan(cfg, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--session-id", "u-1", "--name", "ACME-1 x", "first line\nsecond line with 'quotes' and $(id)"}
	if !reflect.DeepEqual(p.Args, want) {
		t.Errorf("Args = %q, want %q", p.Args, want)
	}
	if _, err := os.Stat(pf); err == nil {
		t.Error("the prompt file must be removed once read")
	}
	if _, err := NewPlan(cfg, o, nil); err == nil {
		t.Error("a missing prompt file must be an error, not a session without its first message")
	}
}

func TestRemoteControlArgs(t *testing.T) {
	cfg := config.Default()
	cfg.Claude.RemoteControl = true
	cases := []struct {
		name string
		o    Options
		want []string
	}{
		{"resume: unnamed, Claude names it", Options{SessionID: "abc"}, []string{"--resume", "abc", "--remote-control"}},
		{"new and titled: named after the title", Options{NewSessionID: "u-1", Name: "ACME-1 fix"},
			[]string{"--session-id", "u-1", "--name", "ACME-1 fix", "--remote-control", "ACME-1 fix"}},
		// The flag must come after the prompt: placed before, the prompt
		// would be swallowed as the remote-control name.
		{"new with a prompt", Options{NewSessionID: "u-1", InitialPrompt: "/init a b"},
			[]string{"--session-id", "u-1", "/init a b", "--remote-control"}},
		{"resume with a prompt", Options{SessionID: "abc", InitialPrompt: "go on", Name: "ignored on resume"},
			[]string{"--resume", "abc", "go on", "--remote-control"}},
	}
	for _, c := range cases {
		if got := Args(cfg, c.o); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Args = %q, want %q", c.name, got, c.want)
		}
	}
	cfg.Claude.RemoteControl = false
	if got := Args(cfg, Options{SessionID: "abc"}); !reflect.DeepEqual(got, []string{"--resume", "abc"}) {
		t.Errorf("off by default: Args = %q", got)
	}
}

type bufCloser struct{ strings.Builder }

func (*bufCloser) Close() error { return nil }

func TestWindowTitle(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	_ = os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755)
	cfg := config.Default()
	cfg.Claude.Bin = bin

	o := Options{Cwd: dir, SessionID: "abc", WindowTitle: "acme-api · ACME-1 fix\x07\x1b]0;evil [1a2b3c4d]"}
	if got, _, err := ParseRunArgs(RunArgs(o)[1:]); err != nil || got.WindowTitle != o.WindowTitle {
		t.Fatalf("round trip lost the window title: %+v %v", got, err)
	}
	// Even if a caller cleared it from the environment, an inherited value
	// is dropped and claudio's own is what remains.
	p, err := NewPlan(cfg, o, []string{"PATH=/usr/bin", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=0"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "acme-api · ACME-1 fix]0;evil [1a2b3c4d]" {
		t.Errorf("Title = %q", p.Title)
	}
	n := 0
	for _, kv := range p.Env {
		if strings.HasPrefix(kv, "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=") {
			n++
			if kv != "CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1" {
				t.Errorf("env has %q", kv)
			}
		}
	}
	if n != 1 {
		t.Errorf("the variable appears %d times in the environment, want once", n)
	}
	desc := p.Describe()
	if !strings.Contains(desc, "env-set: CLAUDE_CODE_DISABLE_TERMINAL_TITLE\n") || !strings.Contains(desc, "title: acme-api · ACME-1 fix") {
		t.Errorf("Describe:\n%s", desc)
	}

	saved := titleOut
	t.Cleanup(func() { titleOut = saved })
	var out bufCloser
	titleOut = func() (io.WriteCloser, error) { return &out, nil }
	p.writeTitle()
	if got := out.String(); got != "\x1b]2;acme-api · ACME-1 fix]0;evil [1a2b3c4d]\x07" {
		t.Errorf("written to the terminal: %q", got)
	}

	// Without a title nothing is written and Claude keeps its own.
	plain, _ := NewPlan(cfg, Options{Cwd: dir, SessionID: "abc"}, []string{"PATH=/usr/bin"})
	out.Reset()
	plain.writeTitle()
	if out.String() != "" || len(plain.EnvSet) != 0 || strings.Contains(plain.Describe(), "title:") {
		t.Errorf("untitled launch touched the title: %q %v", out.String(), plain.EnvSet)
	}
	// No controlling terminal: not an error.
	titleOut = func() (io.WriteCloser, error) { return nil, os.ErrNotExist }
	p.writeTitle()
}
