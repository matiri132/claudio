package titles

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/transcript"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in      string
		tickets []string
		summary string
	}{
		{"ACME-118 ACME-121 nightly ETL retries", []string{"ACME-118", "ACME-121"}, "nightly ETL retries"},
		{"OPS-7 rotate certs", []string{"OPS-7"}, "rotate certs"},
		{"nightly ETL retries", nil, "nightly ETL retries"},
		{"fix ACME-118 regression", nil, "fix ACME-118 regression"}, // only leading keys count
		{"ACME-118", []string{"ACME-118"}, ""},
		{"  ACME-118   spaced   out ", []string{"ACME-118"}, "spaced out"},
		{"acme-118 lower case", nil, "acme-118 lower case"},
		{"A-1 too short a key", nil, "A-1 too short a key"},
		{"UTF-8 encoding fix", []string{"UTF-8"}, "encoding fix"}, // looks like a key; accepted limitation
		{"", nil, ""},
	}
	for _, c := range cases {
		tk, sum := Parse(c.in)
		if !reflect.DeepEqual(tk, c.tickets) || sum != c.summary {
			t.Errorf("Parse(%q) = %v, %q; want %v, %q", c.in, tk, sum, c.tickets, c.summary)
		}
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize("  a\tb\nc\r\n\x1b[31md\x00 "); got != "a b c [31md" {
		t.Errorf("Normalize = %q", got)
	}
}

func copyFixture(t *testing.T) (id, path string) {
	t.Helper()
	home := testkit.HomeWithFixtures(t)
	id = "22222222-2222-4222-8222-222222222222"
	return id, filepath.Join(home, ".claude", "projects", "-home-u-acme-api", id+".jsonl")
}

func TestSetOnStoppedSessionWritesTranscript(t *testing.T) {
	id, path := copyFixture(t)
	before, _ := os.ReadFile(path)

	out, err := Set(id, path, "  ACME-7   rotate\ncerts ", false)
	if err != nil || out != Written {
		t.Fatalf("Set = %v, %v", out, err)
	}
	after, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(after), string(before)) {
		t.Fatal("existing transcript content was modified, not just appended to")
	}
	added := strings.TrimPrefix(string(after), string(before))
	if strings.Count(added, "\n") != 2 || !strings.HasSuffix(added, "\n") {
		t.Fatalf("appended %q, want exactly two newline-terminated lines", added)
	}
	// What claude and claudio read back.
	var custom, agent string
	_ = transcript.Scan(path, func(e transcript.Entry) error {
		if e.Type == transcript.TypeCustomTitle {
			custom = e.CustomTitle
		}
		if e.Type == transcript.TypeAgentName {
			agent = e.AgentName
		}
		return nil
	})
	if custom != "ACME-7 rotate certs" || agent != custom {
		t.Errorf("custom-title=%q agent-name=%q", custom, agent)
	}

	// Same title again: nothing is appended.
	if _, err := Set(id, path, "ACME-7 rotate certs", false); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(path)
	if len(again) != len(after) {
		t.Error("setting the same title appended again")
	}
	if Effective(id, custom) != "ACME-7 rotate certs" {
		t.Errorf("Effective = %q", Effective(id, custom))
	}
}

func TestSetOnLiveSessionDefersAndFlushLater(t *testing.T) {
	id, path := copyFixture(t)
	before, _ := os.ReadFile(path)

	out, err := Set(id, path, "ACME-9 live rename", true)
	if err != nil || out != Deferred {
		t.Fatalf("Set = %v, %v", out, err)
	}
	if now, _ := os.ReadFile(path); string(now) != string(before) {
		t.Fatal("the transcript of a running session was written")
	}
	if Effective(id, "") != "ACME-9 live rename" || !reflect.DeepEqual(PendingIDs(), []string{id}) {
		t.Fatalf("pending title not visible: %q %v", Effective(id, ""), PendingIDs())
	}

	if err := Flush(id, path); err != nil {
		t.Fatal(err)
	}
	if got, _ := LastCustomTitle(path); got != "ACME-9 live rename" {
		t.Errorf("after Flush transcript title = %q", got)
	}
	if len(PendingIDs()) != 0 {
		t.Error("pending title not cleared after Flush")
	}
	if err := Flush(id, path); err != nil {
		t.Errorf("Flush with nothing pending: %v", err)
	}
}

func TestTabTitlePrecedenceAndUpdate(t *testing.T) {
	id, path := copyFixture(t)
	// No tab-titles file: Set must not create one.
	if _, err := Set(id, path, "ACME-1 first", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(TabTitlesDir(), id)); err == nil {
		t.Fatal("Set created a tab-titles file that did not exist")
	}

	// An existing one (kept by a title hook) wins over the transcript and
	// is kept in step by Set.
	_ = os.MkdirAll(TabTitlesDir(), 0o755)
	_ = os.WriteFile(filepath.Join(TabTitlesDir(), id), []byte("OPS-3 from the hook\nsecond line ignored\n"), 0o644)
	if got := Effective(id, "ACME-1 first"); got != "OPS-3 from the hook" {
		t.Errorf("Effective = %q, want the tab title", got)
	}
	if _, err := Set(id, path, "ACME-2 second", false); err != nil {
		t.Fatal(err)
	}
	if got := TabTitle(id); got != "ACME-2 second" {
		t.Errorf("tab title after Set = %q", got)
	}
}

func TestAppendAddsMissingNewline(t *testing.T) {
	testkit.Home(t)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	_ = os.WriteFile(path, []byte(`{"type":"user","sessionId":"s"}`), 0o644) // no trailing newline
	if err := AppendToTranscript(path, "s", "ACME-1 x"); err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := transcript.Scan(path, func(transcript.Entry) error { n++; return nil }); err != nil || n != 3 {
		t.Errorf("lines parsed = %d (err %v), want 3 well-formed lines", n, err)
	}
}

func TestRejections(t *testing.T) {
	id, path := copyFixture(t)
	if _, err := Set(id, path, " \n ", false); err == nil {
		t.Error("empty title accepted")
	}
	if _, err := Set("../evil", path, "x", true); err == nil {
		t.Error("path-like session id accepted")
	}
	if _, err := Set(id, filepath.Join(t.TempDir(), "missing.jsonl"), "x", false); err == nil {
		t.Error("missing transcript: want an error")
	}
	if TabTitle("../x") != "" || Pending("a/b") != "" {
		t.Error("path-like ids must read as empty")
	}
}
