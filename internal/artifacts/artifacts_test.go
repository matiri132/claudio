package artifacts

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/testkit"
)

func fixture(bucket, id string) string {
	return filepath.Join(testkit.FixturesRoot(), bucket, id+".jsonl")
}

// line is one transcript line of a test transcript. Zero fields are left
// out of the JSON, so a line can lack a cwd or a timestamp.
type line struct {
	cwd       string
	ts        string
	sidechain bool

	// tool_use
	id, tool, key, path string
	// tool_result
	resultFor string
	isError   bool
}

func use(id, tool, path, ts string) line {
	key := "file_path"
	if tool == "NotebookEdit" {
		key = "notebook_path"
	}
	return line{cwd: "/home/u/globex", ts: ts, id: id, tool: tool, key: key, path: path}
}

func result(id string, isError bool) line {
	return line{cwd: "/home/u/globex", resultFor: id, isError: isError}
}

// writeTranscript writes lines as a JSONL transcript in a temp dir and
// returns its path.
func writeTranscript(t *testing.T, lines ...line) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, l := range lines {
		entry := map[string]any{"sessionId": "44444444-4444-4444-8444-444444444444", "isSidechain": l.sidechain}
		if l.cwd != "" {
			entry["cwd"] = l.cwd
		}
		if l.ts != "" {
			entry["timestamp"] = l.ts
		}
		if l.resultFor != "" {
			entry["type"] = "user"
			entry["message"] = map[string]any{"role": "user", "content": []any{map[string]any{
				"type": "tool_result", "tool_use_id": l.resultFor, "content": "out", "is_error": l.isError,
			}}}
		} else {
			entry["type"] = "assistant"
			entry["message"] = map[string]any{"id": "msg_" + l.id, "role": "assistant", "content": []any{map[string]any{
				"type": "tool_use", "id": l.id, "name": l.tool, "input": map[string]any{l.key: l.path},
			}}}
		}
		if err := enc.Encode(entry); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFromTranscriptRichFixture(t *testing.T) {
	testkit.Home(t)
	got, err := FromTranscript(fixture("-home-u-acme-api", "11111111-1111-4111-8111-111111111111"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Artifact{
		{Path: "/home/u/acme-api/README.md", Tool: "MultiEdit", Ops: 1, LastChange: mustTime(t, "2026-11-20T10:05:10.000Z")},
		{Path: "/home/u/acme-api/etl/nightly.py", Tool: "Edit", Ops: 1, LastChange: mustTime(t, "2026-11-20T10:00:15.000Z")},
		{Path: "/home/u/acme-api/etl/retry.py", Tool: "Write", Ops: 1, LastChange: mustTime(t, "2026-11-20T10:00:10.000Z")},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d artifacts, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Path != w.Path || g.Tool != w.Tool || g.Ops != w.Ops || !g.LastChange.Equal(w.LastChange) {
			t.Errorf("artifact %d = %+v, want %+v", i, g, w)
		}
		if g.Exists {
			t.Errorf("artifact %d: Exists = true for the fictional path %s", i, g.Path)
		}
	}
	for _, g := range got {
		if g.Path == "/etc/acme/forbidden.conf" {
			t.Errorf("the failed Write to %s must not be an artifact", g.Path)
		}
	}
}

func TestFromTranscriptNotebookFixture(t *testing.T) {
	testkit.Home(t)
	got, err := FromTranscript(fixture("-home-u-initech-web", "33333333-3333-4333-8333-333333333333"))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d artifacts, want 1: %+v", len(got), got)
	}
	a := got[0]
	if a.Path != "/home/u/initech-web/analysis.ipynb" || a.Tool != "NotebookEdit" || a.Ops != 1 {
		t.Errorf("artifact = %+v", a)
	}
}

func TestFromTranscriptEdgeCases(t *testing.T) {
	type want struct {
		path string
		tool string
		ops  int
		last string // RFC 3339, "" for the zero time
	}
	const (
		t1 = "2026-11-25T09:00:01Z"
		t2 = "2026-11-25T09:00:02Z"
		t3 = "2026-11-25T09:00:03Z"
	)
	tests := []struct {
		name  string
		lines []line
		want  []want
	}{
		{
			name: "same path written twice then edited is one artifact",
			lines: []line{
				use("a", "Write", "/home/u/globex/plan.md", t1), result("a", false),
				use("b", "Write", "/home/u/globex/plan.md", t2), result("b", false),
				use("c", "Edit", "/home/u/globex/plan.md", t3), result("c", false),
			},
			want: []want{{"/home/u/globex/plan.md", "Edit", 3, t3}},
		},
		{
			name:  "tool_use without a result is kept",
			lines: []line{use("a", "Write", "/home/u/globex/pending.txt", t1)},
			want:  []want{{"/home/u/globex/pending.txt", "Write", 1, t1}},
		},
		{
			name:  "tool_use with an error result is dropped",
			lines: []line{use("a", "Write", "/home/u/globex/denied.txt", t1), result("a", true)},
			want:  nil,
		},
		{
			name: "error on the second of two operations keeps the first",
			lines: []line{
				use("a", "Write", "/home/u/globex/half.go", t1), result("a", false),
				use("b", "Edit", "/home/u/globex/half.go", t2), result("b", true),
			},
			want: []want{{"/home/u/globex/half.go", "Write", 1, t1}},
		},
		{
			name: "pending operation after a successful one counts",
			lines: []line{
				use("a", "Write", "/home/u/globex/both.go", t1), result("a", false),
				use("b", "MultiEdit", "/home/u/globex/both.go", t2),
			},
			want: []want{{"/home/u/globex/both.go", "MultiEdit", 2, t2}},
		},
		{
			name: "relative and unclean paths collapse onto the same artifact",
			lines: []line{
				use("a", "Write", "docs/guide.md", t1),
				use("b", "Edit", "/home/u/globex/src/../docs/guide.md", t2),
				use("c", "Edit", "./docs/guide.md", t3),
			},
			want: []want{{"/home/u/globex/docs/guide.md", "Edit", 3, t3}},
		},
		{
			name: "empty path and non-writing tools are skipped",
			lines: []line{
				use("a", "Write", "", t1),
				use("b", "Read", "/home/u/globex/read.go", t2),
				use("c", "Bash", "/home/u/globex/bash.go", t3),
			},
			want: nil,
		},
		{
			name:  "relative path without a cwd cannot be resolved",
			lines: []line{{ts: t1, id: "a", tool: "Write", key: "file_path", path: "orphan.txt"}},
			want:  nil,
		},
		{
			name: "sidechain entries are included",
			lines: []line{
				{cwd: "/home/u/globex", ts: t1, sidechain: true, id: "a", tool: "Write", key: "file_path", path: "/home/u/globex/sub.go"},
			},
			want: []want{{"/home/u/globex/sub.go", "Write", 1, t1}},
		},
		{
			name: "most recent first, ties and missing timestamps by path",
			lines: []line{
				use("a", "Write", "/home/u/globex/b.txt", t1),
				use("b", "Write", "/home/u/globex/a.txt", t1),
				use("c", "Write", "/home/u/globex/z.txt", t2),
				use("d", "Write", "/home/u/globex/no-time-2.txt", ""),
				use("e", "Write", "/home/u/globex/no-time-1.txt", ""),
			},
			want: []want{
				{"/home/u/globex/z.txt", "Write", 1, t2},
				{"/home/u/globex/a.txt", "Write", 1, t1},
				{"/home/u/globex/b.txt", "Write", 1, t1},
				{"/home/u/globex/no-time-1.txt", "Write", 1, ""},
				{"/home/u/globex/no-time-2.txt", "Write", 1, ""},
			},
		},
		{
			name:  "notebook path comes from notebook_path",
			lines: []line{use("a", "NotebookEdit", "/home/u/globex/eda.ipynb", t1)},
			want:  []want{{"/home/u/globex/eda.ipynb", "NotebookEdit", 1, t1}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			testkit.Home(t)
			got, err := FromTranscript(writeTranscript(t, tc.lines...))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d artifacts, want %d: %+v", len(got), len(tc.want), got)
			}
			for i, w := range tc.want {
				g := got[i]
				if g.Path != w.path || g.Tool != w.tool || g.Ops != w.ops {
					t.Errorf("artifact %d = %+v, want %+v", i, g, w)
				}
				if w.last == "" {
					if !g.LastChange.IsZero() {
						t.Errorf("artifact %d: LastChange = %v, want zero", i, g.LastChange)
					}
				} else if !g.LastChange.Equal(mustTime(t, w.last)) {
					t.Errorf("artifact %d: LastChange = %v, want %s", i, g.LastChange, w.last)
				}
			}
		})
	}
}

func TestFromTranscriptExcludesClaudeProjects(t *testing.T) {
	home := testkit.Home(t)
	projects := filepath.Join(home, ".claude", "projects")
	memory := filepath.Join(projects, "-home-u-globex", "memory", "MEMORY.md")
	// Shares the prefix of the projects directory without being inside it.
	sibling := filepath.Join(home, ".claude", "projects-notes", "todo.md")
	settings := filepath.Join(home, ".claude", "settings.json")

	got, err := FromTranscript(writeTranscript(t,
		use("a", "Write", memory, "2026-11-25T09:00:01Z"),
		use("b", "Write", sibling, "2026-11-25T09:00:02Z"),
		use("c", "Edit", settings, "2026-11-25T09:00:03Z"),
		use("d", "Write", projects, "2026-11-25T09:00:04Z"),
	))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, a := range got {
		paths = append(paths, a.Path)
	}
	if want := []string{settings, sibling}; !reflect.DeepEqual(paths, want) {
		t.Errorf("paths = %v, want %v", paths, want)
	}
}

func TestFromTranscriptExists(t *testing.T) {
	testkit.Home(t)
	dir := t.TempDir()
	present := filepath.Join(dir, "present.md")
	if err := os.WriteFile(present, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	absent := filepath.Join(dir, "absent.md")

	got, err := FromTranscript(writeTranscript(t,
		use("a", "Write", present, "2026-11-25T09:00:02Z"),
		use("b", "Write", absent, "2026-11-25T09:00:01Z"),
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d artifacts, want 2: %+v", len(got), got)
	}
	if got[0].Path != present || !got[0].Exists {
		t.Errorf("present file: %+v, want Exists", got[0])
	}
	if got[1].Path != absent || got[1].Exists {
		t.Errorf("absent file: %+v, want !Exists", got[1])
	}
}

func TestFromTranscriptMissingFile(t *testing.T) {
	testkit.Home(t)
	got, err := FromTranscript(filepath.Join(t.TempDir(), "nope.jsonl"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
	if got != nil {
		t.Errorf("artifacts = %+v, want nil", got)
	}
}

func TestFromTranscriptNoArtifacts(t *testing.T) {
	testkit.Home(t)
	path := filepath.Join(t.TempDir(), "empty.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"user","message":{"role":"user","content":"hello"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := FromTranscript(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("artifacts = %+v, want none", got)
	}
}

func TestIsDocument(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/home/u/acme-api/README.md", true},
		{"notes.markdown", true},
		{"notes.txt", true},
		{"report.pdf", true},
		{"index.html", true},
		{"index.htm", true},
		{"proposal.docx", true},
		{"budget.xlsx", true},
		{"deck.pptx", true},
		{"export.csv", true},
		{"diagram.png", true},
		{"photo.jpg", true},
		{"photo.jpeg", true},
		{"logo.svg", true},
		{"analysis.ipynb", true},
		{"REPORT.PDF", true},
		{"Summary.Md", true},
		{"/home/u/my docs/it's here.HTML", true},
		{"main.go", false},
		{"etl/nightly.py", false},
		{"config.yaml", false},
		{"data.json", false},
		{"Makefile", false},
		{"archive.md.bak", false},
		{"/home/u/notes.md/main.go", false},
		{".md", true},
		{"md", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := IsDocument(tc.path); got != tc.want {
			t.Errorf("IsDocument(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestOpenCommandKeepsPathAsOneArgument(t *testing.T) {
	for _, path := range []string{
		"/home/u/globex/plan.md",
		"/home/u/my docs/it's a plan; rm -rf $HOME.md",
		`/home/u/globex/"quoted" & co.md`,
	} {
		got := OpenCommand(path)
		if want := []string{"xdg-open", path}; !reflect.DeepEqual(got, want) {
			t.Errorf("OpenCommand(%q) = %q, want %q", path, got, want)
		}
	}
}

// stubStart replaces the process starter for the test and records every
// argv it receives, so no real program is ever launched.
func stubStart(t *testing.T, err error) *[][]string {
	t.Helper()
	var calls [][]string
	prev := start
	start = func(argv []string) error {
		calls = append(calls, argv)
		return err
	}
	t.Cleanup(func() { start = prev })
	return &calls
}

func TestOpen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "it's a plan.md")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	calls := stubStart(t, nil)
	if err := Open(path); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"xdg-open", path}}; !reflect.DeepEqual(*calls, want) {
		t.Errorf("starter calls = %q, want %q", *calls, want)
	}
}

func TestOpenMissingFile(t *testing.T) {
	calls := stubStart(t, nil)
	err := Open(filepath.Join(t.TempDir(), "gone.md"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want fs.ErrNotExist", err)
	}
	if len(*calls) != 0 {
		t.Errorf("starter was called for a missing file: %q", *calls)
	}
}

func TestOpenReportsStarterError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// What exec returns when xdg-open is not installed.
	notFound := errors.New("executable file not found in $PATH")
	stubStart(t, notFound)
	if err := Open(path); !errors.Is(err, notFound) {
		t.Errorf("err = %v, want it to wrap %v", err, notFound)
	}
}
