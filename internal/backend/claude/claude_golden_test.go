package claude

import (
	"context"
	"path/filepath"
	"sort"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/testkit"
)

// Snapshot of what the Claude backend extracts from the transcript
// fixtures. Any change to the parser shows up here as a golden diff, which
// is the regression net for refactors of the session pipeline.
func TestListSessionsGolden(t *testing.T) {
	testkit.Home(t)
	t.Setenv("CLAUDIO_PROJECTS_ROOT", testkit.FixturesRoot())

	got, err := New().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].ID < got[j].ID })
	for i := range got {
		normalize(&got[i])
	}
	testkit.GoldenJSON(t, "list_sessions.golden.json", got)
}

// normalize strips what depends on the checkout location.
func normalize(s *domain.SessionSummary) {
	rel, err := filepath.Rel(testkit.FixturesRoot(), s.FilePath)
	if err == nil {
		s.FilePath = filepath.ToSlash(rel)
	}
	s.StartedAt = s.StartedAt.UTC()
	s.LastActivity = s.LastActivity.UTC()
}
