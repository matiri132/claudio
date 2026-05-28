package claudefs

import (
	"os"
	"testing"
)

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
