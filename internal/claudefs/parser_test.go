package claudefs

import (
	"os"
	"path/filepath"
	"testing"
)

// A session may `cd` mid-run, so its transcript records several cwd
// values. Claude buckets the session by its launch cwd (the parent dir
// name), and `claude --resume` only works from that cwd. ParseSummary
// must therefore pick the cwd matching the bucket, not the first seen.
func TestParseSummary_CwdMatchesBucket(t *testing.T) {
	dir := t.TempDir()
	// Bucket dir encodes /home/u/proj; transcript's first cwd is a deeper
	// path the session cd'd into, which must NOT be chosen.
	bucket := filepath.Join(dir, "-home-u-proj")
	if err := os.MkdirAll(bucket, 0o755); err != nil {
		t.Fatal(err)
	}
	jsonl := filepath.Join(bucket, "sess.jsonl")
	lines := `{"type":"file-history-snapshot"}
{"type":"user","sessionId":"sess","cwd":"/home/u/proj/sub"}
{"type":"assistant","cwd":"/home/u/proj"}
`
	if err := os.WriteFile(jsonl, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ParseSummary(jsonl)
	if err != nil {
		t.Fatalf("ParseSummary: %v", err)
	}
	if s.Cwd != "/home/u/proj" {
		t.Errorf("Cwd = %q, want %q (the launch cwd matching the bucket)", s.Cwd, "/home/u/proj")
	}
}

// When no transcript cwd encodes to the bucket dir, fall back to the
// first cwd seen so the session still has a recoverable launch dir.
func TestParseSummary_CwdFallsBackToFirst(t *testing.T) {
	dir := t.TempDir()
	bucket := filepath.Join(dir, "-some-other-bucket")
	if err := os.MkdirAll(bucket, 0o755); err != nil {
		t.Fatal(err)
	}
	jsonl := filepath.Join(bucket, "sess.jsonl")
	lines := `{"type":"user","sessionId":"sess","cwd":"/home/u/proj"}
{"type":"assistant","cwd":"/home/u/proj/sub"}
`
	if err := os.WriteFile(jsonl, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ParseSummary(jsonl)
	if err != nil {
		t.Fatalf("ParseSummary: %v", err)
	}
	if s.Cwd != "/home/u/proj" {
		t.Errorf("Cwd = %q, want first-seen %q", s.Cwd, "/home/u/proj")
	}
}

// Smoke test against a real JSONL — opt-in via CLAUDIO_TEST_JSONL=<path>.
func TestParseSummary_Smoke(t *testing.T) {
	path := os.Getenv("CLAUDIO_TEST_JSONL")
	if path == "" {
		t.Skip("set CLAUDIO_TEST_JSONL to a real transcript path to run")
	}
	s, err := ParseSummary(path)
	if err != nil {
		t.Fatalf("ParseSummary: %v", err)
	}
	if s.ID == "" {
		t.Errorf("expected non-empty session id")
	}
	if s.Turns == 0 && s.AssistantMsgs == 0 {
		t.Errorf("expected at least one turn or assistant msg")
	}
	t.Logf("id=%s title=%q model=%s turns=%d in=%d out=%d cacheR=%d cacheC=%d started=%s last=%s",
		s.ID, s.Title, s.Model, s.Turns, s.InputTokens, s.OutputTokens,
		s.CacheReadTokens, s.CacheCreationTokens, s.StartedAt, s.LastActivity)
}
