package conversation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

const richSession = "11111111-1111-4111-8111-111111111111"

func richFixture() string {
	return filepath.Join(testkit.FixturesRoot(), "-home-u-acme-api", richSession+".jsonl")
}

// writeTranscript writes entries as JSONL into a temp dir and returns the path.
func writeTranscript(t *testing.T, entries ...any) string {
	t.Helper()
	var sb strings.Builder
	for _, e := range entries {
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
		sb.WriteByte('\n')
	}
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

type m = map[string]any

func userText(text string) m {
	return m{"type": "user", "timestamp": "2026-11-20T10:00:00.000Z", "message": m{"role": "user", "content": text}}
}

func assistant(model string, blocks ...m) m {
	return m{"type": "assistant", "timestamp": "2026-11-20T10:00:01.000Z", "message": m{"role": "assistant", "model": model, "content": blocks}}
}

func toolUse(id, name string, input m) m {
	return m{"type": "tool_use", "id": id, "name": name, "input": input}
}

func toolResult(id, content string, isError bool) m {
	return m{"type": "user", "message": m{"role": "user", "content": []m{
		{"type": "tool_result", "tool_use_id": id, "content": content, "is_error": isError},
	}}}
}

func mustLoad(t *testing.T, path string) []Item {
	t.Helper()
	items, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func texts(lines []Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Text
	}
	return out
}

func TestLoadRichFixture(t *testing.T) {
	items := mustLoad(t, richFixture())

	type want struct {
		kind    Kind
		text    string // substring of Text
		tool    string
		summary string
		result  string
		isError bool
	}
	wants := []want{
		{kind: KindUser, text: "Add retries to the nightly ETL job."},
		{kind: KindThinking, text: "The job has no retry policy."},
		{kind: KindAssistant, text: "exponential backoff"},
		{kind: KindTool, tool: "Write", summary: "/home/u/acme-api/etl/retry.py", result: "File created successfully"},
		{kind: KindTool, tool: "Edit", summary: "etl/nightly.py", result: "The file has been updated"},
		{kind: KindTool, tool: "Write", summary: "/etc/acme/forbidden.conf", result: "EACCES: permission denied", isError: true},
		{kind: KindTool, tool: "Bash", summary: "pytest etl/ -q", result: "4 passed in 0.31s"},
		{kind: KindNotice, text: "API Error"},
		{kind: KindUser, text: "Also document it in the README."},
		{kind: KindTool, tool: "MultiEdit", summary: "/home/u/acme-api/README.md", result: "Applied 1 edit"},
		{kind: KindNotice, text: "Interrupted by user"},
	}
	if len(items) != len(wants) {
		t.Fatalf("got %d items, want %d: %+v", len(items), len(wants), items)
	}
	for i, w := range wants {
		it := items[i]
		if it.Kind != w.kind {
			t.Errorf("item %d: kind = %d, want %d", i, it.Kind, w.kind)
			continue
		}
		if it.Time.IsZero() {
			t.Errorf("item %d: zero time", i)
		}
		if w.kind != KindTool {
			if it.Tool != nil {
				t.Errorf("item %d: unexpected Tool", i)
			}
			if !strings.Contains(it.Text, w.text) {
				t.Errorf("item %d: text = %q, want it to contain %q", i, it.Text, w.text)
			}
			continue
		}
		if it.Tool == nil {
			t.Errorf("item %d: nil Tool", i)
			continue
		}
		got := *it.Tool
		if got.Name != w.tool || got.Summary != w.summary || got.Result != w.result || got.IsError != w.isError {
			t.Errorf("item %d: tool = %+v, want %+v", i, got, w)
		}
		if got.Pending {
			t.Errorf("item %d: tool %s is pending", i, got.Name)
		}
	}
	if items[0].Text != "Add retries to the nightly ETL job." {
		t.Errorf("first item text = %q", items[0].Text)
	}
	if items[10].Text != "Interrupted by user" {
		t.Errorf("interruption text = %q", items[10].Text)
	}
	for _, it := range items {
		if strings.Contains(it.Text, "subagent note") {
			t.Error("sidechain line produced an item")
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.jsonl")); err == nil {
		t.Fatal("want an error for a missing file")
	}
}

func TestEmptyTranscript(t *testing.T) {
	items := mustLoad(t, writeTranscript(t))
	if len(items) != 0 {
		t.Fatalf("items = %+v, want none", items)
	}
	if lines := Render(items, RenderOptions{Width: 80}); len(lines) != 0 {
		t.Fatalf("lines = %+v, want none", lines)
	}
}

func TestLoadPendingTool(t *testing.T) {
	items := mustLoad(t, writeTranscript(t,
		userText("Deploy the initech site."),
		assistant("claude-fable-5-2", toolUse("tu_1", "Bash", m{"command": "make deploy"})),
		// A result nobody asked for must not attach to anything.
		toolResult("tu_unknown", "stray", false),
	))
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(items), items)
	}
	tool := items[1].Tool
	if tool == nil || !tool.Pending || tool.Result != "" || tool.Summary != "make deploy" {
		t.Fatalf("tool = %+v, want a pending Bash with no result", tool)
	}
	lines := Render(items, RenderOptions{Width: 80})
	if got := lines[2].Text; got != "⚙ Bash  make deploy (running)" {
		t.Errorf("pending head = %q", got)
	}
}

func TestLoadRules(t *testing.T) {
	items := mustLoad(t, writeTranscript(t,
		userText("   \n "),
		m{"type": "user", "message": m{"role": "user", "content": []m{
			{"type": "text", "text": "[Request interrupted by user for tool use]"},
		}}},
		assistant("<synthetic>", m{"type": "text", "text": "Prompt is too long"}),
		assistant("claude-fable-5-2",
			m{"type": "text", "text": ""},
			toolUse("tu_1", "Grep", m{"pattern": "retry", "path": "etl"}),
			toolUse("tu_2", "Agent", m{"prompt": "Survey the globex repo\nand report", "description": "Survey repo"}),
			toolUse("tu_3", "TodoWrite", m{"todos": []string{}}),
			toolUse("tu_4", "Bash", m{"command": "cat <<'EOF' > notes.txt\nhello\nEOF"}),
			toolUse("tu_5", "Read", m{"file_path": "/home/u/globex/main.go"}),
		),
		m{"type": "system", "subtype": "local_command", "content": "Set model to fable"},
		m{"type": "system", "subtype": "local_command", "content": ""},
		m{"type": "system", "subtype": "turn_duration", "durationMs": 10},
		m{"type": "system", "subtype": "something_new", "content": "ignored"},
		m{"type": "custom-title", "customTitle": "globex survey"},
		m{"type": "brand-new-type", "content": "ignored"},
		m{"type": "user", "isSidechain": true, "message": m{"role": "user", "content": "subagent prompt"}},
	))

	var got []string
	for _, it := range items {
		if it.Kind == KindTool {
			got = append(got, "tool:"+it.Tool.Name+":"+it.Tool.Summary)
		} else {
			got = append(got, map[Kind]string{KindUser: "user", KindAssistant: "assistant", KindThinking: "thinking", KindNotice: "notice"}[it.Kind]+":"+it.Text)
		}
	}
	want := []string{
		"notice:Interrupted by user",
		"notice:Prompt is too long",
		"tool:Grep:retry",
		"tool:Agent:Survey repo",
		"tool:TodoWrite:",
		"tool:Bash:cat <<'EOF' > notes.txt …",
		"tool:Read:/home/u/globex/main.go",
		"notice:Set model to fable",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("items:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLoadPastedContent(t *testing.T) {
	items := mustLoad(t, writeTranscript(t,
		userText("Explain this log:\n<pasted_content id=\"1\" kind=\"text\">\nline one\nline two\nline three\n</pasted_content>\nThanks."),
	))
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	want := "Explain this log:\n[pasted text, 3 lines]\nThanks."
	if items[0].Text != want {
		t.Errorf("text = %q, want %q", items[0].Text, want)
	}
}

func TestSearch(t *testing.T) {
	lines := Render(mustLoad(t, richFixture()), RenderOptions{Width: 80, ShowThinking: true})

	for _, q := range []string{"", "   ", "\t"} {
		if got := Search(lines, q); got != nil {
			t.Errorf("Search(%q) = %v, want nil", q, got)
		}
	}

	hits := Search(lines, "RETR")
	if len(hits) != 3 {
		t.Fatalf("Search(RETR) = %v, want 3 hits (prompt, thinking, answer)", hits)
	}
	if !sort.IntsAreSorted(hits) {
		t.Errorf("hits not ascending: %v", hits)
	}
	for _, i := range hits {
		if lines[i].Kind == KindTool {
			t.Errorf("hit %d is a tool line: %q", i, lines[i].Text)
		}
		if !strings.Contains(strings.ToLower(lines[i].Text), "retr") {
			t.Errorf("hit %d does not match: %q", i, lines[i].Text)
		}
	}

	// "pytest" only appears in a tool command and "passed" only in its result.
	for _, q := range []string{"pytest", "passed"} {
		if got := Search(lines, q); len(got) != 0 {
			t.Errorf("Search(%q) = %v, want no hits in tool lines", q, got)
		}
	}
	if got := Search(lines, "no such text"); len(got) != 0 {
		t.Errorf("unexpected hits: %v", got)
	}
}

// Real transcripts carry entries the user never typed. They must not be
// shown as if the person had written them.
func TestLoadFiltersGeneratedUserText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	lines := []string{
		`{"type":"user","isMeta":true,"message":{"role":"user","content":"Caveat: the messages below were generated by the user while running local commands."}}`,
		`{"type":"user","message":{"role":"user","content":"<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args></command-args>"}}`,
		`{"type":"user","message":{"role":"user","content":"<local-command-stdout>Set model to opus</local-command-stdout>"}}`,
		`{"type":"user","message":{"role":"user","content":"<system-reminder>internal note</system-reminder>"}}`,
		`{"type":"user","message":{"role":"user","content":"<bash-input>git status</bash-input>"}}`,
		`{"type":"user","message":{"role":"user","content":"<bash-stdout>On branch main</bash-stdout><bash-stderr></bash-stderr>"}}`,
		`{"type":"user","message":{"role":"user","content":"<task-notification><task-id>x</task-id></task-notification>"}}`,
		`{"type":"user","message":{"role":"user","content":"a real question about <command-name> tags"}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %+v, want the slash command, the shell command and the real question", items)
	}
	if items[1].Kind != KindNotice || items[1].Text != "ran ! git status" {
		t.Errorf("shell command item = %+v", items[1])
	}
	if items[0].Kind != KindNotice || items[0].Text != "ran /model" {
		t.Errorf("slash command item = %+v", items[0])
	}
	if items[2].Kind != KindUser || !strings.Contains(items[2].Text, "a real question") {
		t.Errorf("typed text item = %+v", items[2])
	}
}
