package handoff

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/matiri132/claudio/internal/testkit"
)

var fixedTime = time.Date(2026, 3, 14, 9, 30, 0, 0, time.UTC)

func fixedNote() Note {
	return Note{
		FromTitle: "ACME-118 billing export",
		FromID:    "11111111-2222-4333-8444-555555555555",
		Focus:     "finish the CSV exporter retries",
		Body:      "## State\n\nRetries are wired in `export/retry.go`.\n\n## Remaining\n\n- backoff cap",
		CreatedAt: fixedTime,
	}
}

func TestRequest(t *testing.T) {
	focus := "finish the CSV exporter retries (ACME-118), not the UI"
	got := Request(focus)
	if !strings.Contains(got, focus) {
		t.Errorf("Request does not contain the focus verbatim:\n%s", got)
	}
	if !strings.Contains(got, "Title:") {
		t.Errorf("Request does not mention the title line:\n%s", got)
	}
	if got != Request(focus) {
		t.Error("Request is not deterministic")
	}
	if n := len(strings.Fields(Request(""))); n >= 150 {
		t.Errorf("Request has %d words without the focus, want < 150", n)
	}
	for _, want := range []string{"Markdown", "tools", "secrets", "by name", "language", "same directory"} {
		if !strings.Contains(got, want) {
			t.Errorf("Request does not mention %q", want)
		}
	}
}

func TestParseReply(t *testing.T) {
	cases := []struct {
		name, reply, title, body string
	}{
		{"plain", "Title: exporter retries\n\n## State\nok", "exporter retries", "## State\nok"},
		{"bold", "**Title:** exporter retries\n\nbody", "exporter retries", "body"},
		{"bold label only", "**Title**: exporter retries\nbody", "exporter retries", "body"},
		{"dash", "Title - exporter retries\n\nbody", "exporter retries", "body"},
		{"backticks", "Title: `exporter retries`\n\nbody", "exporter retries", "body"},
		{"leading blank lines", "\n\n  \nTitle: exporter retries\nbody\n\n", "exporter retries", "body"},
		{"upper case", "TITLE: Exporter Retries\nbody", "Exporter Retries", "body"},
		{"crlf", "Title: exporter retries\r\n\r\nbody\r\nmore", "exporter retries", "body\nmore"},
		{"no title line", "\n## State\n\nok\n", "", "## State\n\nok"},
		{"title only", "Title: exporter retries\n", "exporter retries", ""},
		{"later title line stays", "Title: exporter retries\n\nintro\nTitle: of the report column\nend", "exporter retries", "intro\nTitle: of the report column\nend"},
		{"title line only first", "intro\nTitle: not a title\nend", "", "intro\nTitle: not a title\nend"},
		{"hyphenated prose is not a title", "Title-case the headings\nbody", "", "Title-case the headings\nbody"},
		{"empty", "  \n", "", ""},
	}
	for _, c := range cases {
		title, body := ParseReply(c.reply)
		if title != c.title || body != c.body {
			t.Errorf("%s: ParseReply = (%q, %q), want (%q, %q)", c.name, title, body, c.title, c.body)
		}
	}
}

func TestDocument(t *testing.T) {
	want := "<!-- claudio handoff · from \"ACME-118 billing export\" (11111111-2222-4333-8444-555555555555) · 2026-03-14T09:30:00Z -->\n" +
		"\n" +
		"# Handoff: finish the CSV exporter retries\n" +
		"\n" +
		"## State\n\nRetries are wired in `export/retry.go`.\n\n## Remaining\n\n- backoff cap\n"
	if got := fixedNote().Document(); got != want {
		t.Errorf("Document =\n%s\nwant\n%s", got, want)
	}

	n := fixedNote()
	n.FromTitle = "odd --> title\nsecond line"
	n.Body = "\nbody\n\n\n"
	got := n.Document()
	if strings.Count(got, "-->") != 1 || !strings.HasSuffix(strings.SplitN(got, "\n", 2)[0], "-->") {
		t.Errorf("header comment is broken by the title:\n%s", got)
	}
	if !strings.HasSuffix(got, "\n\nbody\n") {
		t.Errorf("body is not normalised to one trailing newline: %q", got)
	}
}

func TestSave(t *testing.T) {
	home := testkit.Home(t)
	n := fixedNote()
	id := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"

	path, err := n.Save(id)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "handoffs")
	if path != filepath.Join(dir, id+".md") || path != Path(id) || Dir() != dir {
		t.Errorf("path = %q, Path = %q, Dir = %q", path, Path(id), Dir())
	}
	assertFile(t, path, n.Document())
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, err = %v, want 0700", fi.Mode().Perm(), err)
	}

	n.Body = "rewritten"
	if _, err := n.Save(id); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	assertFile(t, path, n.Document())

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != id+".md" {
		t.Errorf("unexpected files left in %s: %v", dir, entries)
	}

	for _, bad := range []string{"", "..", "../escape", "a/b"} {
		if _, err := n.Save(bad); err == nil {
			t.Errorf("Save(%q): want an error", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "escape.md")); err == nil {
		t.Error("Save wrote outside the handoffs directory")
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s =\n%s\nwant\n%s", path, got, want)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("%s mode = %v, want 0600", path, fi.Mode().Perm())
	}
}

func TestInitialPrompt(t *testing.T) {
	n := fixedNote()
	file := "/home/acme/.claude/handoffs/x.md"
	got := n.InitialPrompt(file)
	for _, want := range []string{file, `"ACME-118 billing export"`, "\n---\n", n.Body} {
		if !strings.Contains(got, want) {
			t.Errorf("InitialPrompt does not contain %q:\n%s", want, got)
		}
	}
	head, body, _ := strings.Cut(got, "\n---\n")
	if strings.Contains(strings.TrimSpace(head), "\n") {
		t.Errorf("the introduction is not a single line: %q", head)
	}
	if strings.TrimSpace(body) != n.Body {
		t.Errorf("after the separator = %q, want the body", body)
	}
	if strings.HasPrefix(got, "-") {
		t.Error("the prompt would be read as a flag by the CLI")
	}
}

func TestSessionTitle(t *testing.T) {
	long := "migrate the nightly reconciliation job of globex to the new queue, then delete the cron"
	cases := []struct {
		name       string
		tickets    []string
		modelTitle string
		focus      string
		want       string
	}{
		{"tickets and model title", []string{"ACME-118", "ACME-120"}, "exporter retries", "anything", "ACME-118 ACME-120 exporter retries"},
		{"tickets and focus fallback", []string{"ACME-118"}, "", "fix the retries.", "ACME-118 fix the retries"},
		{"long focus", nil, "", long, "migrate the nightly reconciliation job"},
		{"long focus cut before punctuation", nil, "", "migrate the nightly reconciliation job, then the rest", "migrate the nightly reconciliation job"},
		{"one very long word", nil, "", strings.Repeat("x", 60), strings.Repeat("x", 40)},
		{"no tickets", nil, "exporter retries", "", "exporter retries"},
		{"untidy input", []string{" ACME-118 ", ""}, "  exporter \n retries ", "", "ACME-118 exporter retries"},
		{"only tickets", []string{"ACME-118"}, "", "", "ACME-118"},
		{"empty", nil, "", "", ""},
	}
	for _, c := range cases {
		got := SessionTitle(c.tickets, c.modelTitle, c.focus)
		if got != c.want {
			t.Errorf("%s: SessionTitle = %q, want %q", c.name, got, c.want)
		}
		if got != strings.TrimSpace(got) || strings.Contains(got, "  ") {
			t.Errorf("%s: SessionTitle = %q has stray spaces", c.name, got)
		}
	}
	if got := SessionTitle(nil, "", long); utf8.RuneCountInString(got) > 40 {
		t.Errorf("fallback title %q is longer than 40 characters", got)
	}
}

func TestArgs(t *testing.T) {
	want := []string{"-p", "--resume", "abc", "--fork-session", "--no-session-persistence", Request("the retries")}
	if got := Args("abc", "the retries"); !reflect.DeepEqual(got, want) {
		t.Errorf("Args = %q, want %q", got, want)
	}
}

func testSource(t *testing.T) Source {
	return Source{
		SessionID: "11111111-2222-4333-8444-555555555555",
		Cwd:       t.TempDir(),
		Title:     "ACME-118 billing export",
		Tickets:   []string{"ACME-118"},
	}
}

func TestGenerate(t *testing.T) {
	home := testkit.Home(t)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_CHILD_SESSION", "1")
	t.Setenv("CLAUDE_CODE_USE_BEDROCK", "1")
	src := testSource(t)
	focus := "finish the CSV exporter retries"

	var gotBin, gotDir string
	var gotArgs, gotEnv []string
	run := func(_ context.Context, bin string, args []string, dir string, env []string) (string, error) {
		gotBin, gotArgs, gotDir, gotEnv = bin, args, dir, env
		return "Title: exporter retries\n\n## State\n\nRetries are wired.\n", nil
	}

	res, err := Generate(context.Background(), "", src, focus, run, fixedTime)
	if err != nil {
		t.Fatal(err)
	}
	if gotBin != "claude" {
		t.Errorf("bin = %q, want claude", gotBin)
	}
	if !reflect.DeepEqual(gotArgs, Args(src.SessionID, focus)) {
		t.Errorf("args = %q", gotArgs)
	}
	if gotDir != src.Cwd {
		t.Errorf("dir = %q, want %q", gotDir, src.Cwd)
	}
	// Names only: a failure here must not print environment values.
	names := map[string]bool{}
	for _, kv := range gotEnv {
		name, _, _ := strings.Cut(kv, "=")
		names[name] = true
	}
	for _, banned := range []string{"CLAUDECODE", "CLAUDE_CODE_CHILD_SESSION"} {
		if names[banned] {
			t.Errorf("env passed to the runner contains %s", banned)
		}
	}
	for _, kept := range []string{"HOME", "CLAUDE_CODE_USE_BEDROCK"} {
		if !names[kept] {
			t.Errorf("env passed to the runner lost %s", kept)
		}
	}

	body := "## State\n\nRetries are wired."
	note := Note{FromTitle: src.Title, FromID: src.SessionID, Focus: focus, Body: body, CreatedAt: fixedTime}
	if len(res.NewSessionID) != 36 || res.NewSessionID == src.SessionID {
		t.Errorf("NewSessionID = %q", res.NewSessionID)
	}
	if res.Title != "ACME-118 exporter retries" {
		t.Errorf("Title = %q", res.Title)
	}
	if res.File != filepath.Join(home, ".claude", "handoffs", res.NewSessionID+".md") {
		t.Errorf("File = %q", res.File)
	}
	if res.Prompt != note.InitialPrompt(res.File) {
		t.Errorf("Prompt = %q", res.Prompt)
	}
	assertFile(t, res.File, note.Document())

	if _, err := Generate(context.Background(), "/opt/acme/claude", src, focus, run, fixedTime); err != nil || gotBin != "/opt/acme/claude" {
		t.Errorf("explicit bin: bin = %q, err = %v", gotBin, err)
	}
}

func TestGenerateTitleFallsBackToFocus(t *testing.T) {
	testkit.Home(t)
	run := func(context.Context, string, []string, string, []string) (string, error) {
		return "## State\n\nno title line here", nil
	}
	res, err := Generate(context.Background(), "", testSource(t), "fix the retries.", run, fixedTime)
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "ACME-118 fix the retries" {
		t.Errorf("Title = %q", res.Title)
	}
}

func TestGenerateErrors(t *testing.T) {
	home := testkit.Home(t)
	ok := func(context.Context, string, []string, string, []string) (string, error) {
		return "Title: x y\n\nbody", nil
	}
	boom := errors.New("exit status 3: session not found")
	src := testSource(t)
	noID, noCwd := src, src
	noID.SessionID, noCwd.Cwd = "", ""

	cases := []struct {
		name  string
		src   Source
		focus string
		run   Runner
		want  string
	}{
		{"empty focus", src, "  \n", ok, "focus"},
		{"no session id", noID, "x", ok, "id"},
		{"no cwd", noCwd, "x", ok, "cwd"},
		{"runner error", src, "x", func(context.Context, string, []string, string, []string) (string, error) { return "", boom }, src.SessionID},
		{"empty body", src, "x", func(context.Context, string, []string, string, []string) (string, error) {
			return "Title: exporter retries\n\n", nil
		}, "empty"},
		{"empty reply", src, "x", func(context.Context, string, []string, string, []string) (string, error) { return "", nil }, "empty"},
	}
	for _, c := range cases {
		res, err := Generate(context.Background(), "", c.src, c.focus, c.run, fixedTime)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", c.name, err, c.want)
		}
		if !reflect.DeepEqual(res, Result{}) {
			t.Errorf("%s: result = %+v, want the zero value", c.name, res)
		}
		if c.name == "runner error" && !errors.Is(err, boom) {
			t.Errorf("%s: the runner error is not wrapped: %v", c.name, err)
		}
		if entries, _ := os.ReadDir(filepath.Join(home, ".claude", "handoffs")); len(entries) != 0 {
			t.Errorf("%s: a file was written: %v", c.name, entries)
		}
	}
}

// fakeClaude writes a shell script standing in for the CLI. No model and no
// real claude binary is ever involved.
func fakeClaude(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExecRunner(t *testing.T) {
	testkit.Home(t)
	dir := t.TempDir()
	bin := fakeClaude(t, `printf 'Title: exporter retries\n\nargs=%s cwd=%s marker=%s leak=%s\n' "$#" "$PWD" "$HANDOFF_MARKER" "${HOME:-unset}"`)

	out, err := ExecRunner(context.Background(), bin, Args("abc", "the retries"), dir, []string{"HANDOFF_MARKER=initech"})
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(dir)
	want := "Title: exporter retries\n\nargs=6 cwd=" + resolved + " marker=initech leak=unset\n"
	if out != want && out != strings.Replace(want, resolved, dir, 1) {
		t.Errorf("stdout = %q, want %q", out, want)
	}

	// A nil environment must not fall back to inheriting the caller's.
	out, err = ExecRunner(context.Background(), bin, nil, dir, nil)
	if err != nil || !strings.Contains(out, "leak=unset") {
		t.Errorf("nil env: stdout = %q, err = %v", out, err)
	}
}

func TestExecRunnerFailure(t *testing.T) {
	bin := fakeClaude(t, `echo "partial output"; echo "No conversation found with session ID: abc" >&2; exit 3`)
	out, err := ExecRunner(context.Background(), bin, nil, t.TempDir(), []string{})
	if err == nil {
		t.Fatal("want an error")
	}
	if out != "" {
		t.Errorf("stdout = %q, want it dropped on failure", out)
	}
	for _, want := range []string{"No conversation found with session ID: abc", "exit status 3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}

	if _, err := ExecRunner(context.Background(), filepath.Join(t.TempDir(), "missing"), nil, t.TempDir(), nil); err == nil {
		t.Error("missing binary: want an error")
	}
}

func TestExecRunnerCancel(t *testing.T) {
	// The child keeps the output pipes open, as a CLI with helper
	// processes would; cancellation must not wait for it.
	bin := fakeClaude(t, `sleep 30 & wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := ExecRunner(ctx, bin, nil, t.TempDir(), []string{"PATH=/usr/bin:/bin"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the context error", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("ExecRunner returned after %v, want it stopped by the context", d)
	}
}
