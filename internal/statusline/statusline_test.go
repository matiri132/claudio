package statusline

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

// Each session's cache holds the status-line input as Claude sent it: the
// context use and the cost reach claudio, and a session without a cost
// has none.
func TestReadAllSessionsCost(t *testing.T) {
	testkit.Home(t)
	if err := os.MkdirAll(SessionsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{
		"with-cost": `{"session_id":"with-cost","context_window":{"used_percentage":41},"cost":{"total_cost_usd":3.1,"total_duration_ms":120000}}`,
		"no-cost":   `{"session_id":"no-cost","context_window":{"used_percentage":12}}`,
	} {
		if err := os.WriteFile(filepath.Join(SessionsDir(), id+".json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all := ReadAllSessions()
	if d := all["with-cost"]; d == nil || d.Cost == nil || d.Cost.TotalCostUSD != 3.1 || d.ContextWindow.UsedPercentage != 41 {
		t.Fatalf("with-cost = %+v", d)
	}
	if d := all["no-cost"]; d == nil || d.Cost != nil {
		t.Fatalf("no-cost = %+v", d)
	}
}
