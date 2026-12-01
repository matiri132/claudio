package claudefs_test

import (
	"testing"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/usage"
)

// The per-session summary and the usage package count tokens by different
// code paths. They must agree on every fixture, or the session list and
// the banner would contradict each other.
func TestSummaryTokensMatchUsagePackage(t *testing.T) {
	files, err := claudefs.ListJSONLs(testkit.FixturesRoot())
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, f := range files {
		s, err := claudefs.ParseSummary(f)
		if err != nil {
			t.Fatal(err)
		}
		u, err := usage.Session(f)
		if err != nil {
			t.Fatal(err)
		}
		if s.InputTokens != u.Input || s.OutputTokens != u.Output ||
			s.CacheReadTokens != u.CacheRead || s.CacheCreationTokens != u.CacheCreation {
			t.Errorf("%s: summary %d/%d/%d/%d, usage %d/%d/%d/%d", s.ID,
				s.InputTokens, s.OutputTokens, s.CacheReadTokens, s.CacheCreationTokens,
				u.Input, u.Output, u.CacheRead, u.CacheCreation)
		}
	}
}

func TestTurnsCountOnlyTypedPrompts(t *testing.T) {
	root := testkit.FixturesRoot()
	s, err := claudefs.ParseSummary(root + "/-home-u-acme-api/11111111-1111-4111-8111-111111111111.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	// Two prompts typed; five tool results and one interruption marker are
	// also "user" lines and must not count. Six distinct messages from
	// Claude: msg_a1 (two lines) to msg_a6; the sidechain and the
	// <synthetic> one are not counted.
	if s.Turns != 2 || s.UserMsgs != 2 || s.AssistantMsgs != 6 {
		t.Errorf("Turns=%d UserMsgs=%d AssistantMsgs=%d, want 2/2/6", s.Turns, s.UserMsgs, s.AssistantMsgs)
	}
}
