package activity

import (
	"testing"

	"github.com/matiri132/claudio/internal/domain"
)

// A session is open while its claude runs: the process was found, or the
// status hooks report it.
func TestOpen(t *testing.T) {
	for _, c := range []struct {
		s    domain.SessionSummary
		want bool
	}{
		{domain.SessionSummary{}, false},
		{domain.SessionSummary{Live: true}, true},
		{domain.SessionSummary{Status: domain.StatusWaiting}, true},
	} {
		if got := Open(c.s); got != c.want {
			t.Errorf("Open(%+v) = %v, want %v", c.s, got, c.want)
		}
	}
}
