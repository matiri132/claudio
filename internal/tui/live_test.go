package tui

import (
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/procs"
)

// The case that marked the wrong session: three claudes in one folder, one
// of them on a session just resumed, older than a closed one.
func TestMarkLiveTrustsTheSessionAProcessNames(t *testing.T) {
	now := time.Now()
	at := func(min int) time.Time { return now.Add(-time.Duration(min) * time.Minute) }
	sessions := []domain.SessionSummary{
		{ID: "busy-1", Cwd: "/yalo", LastActivity: at(0)},
		{ID: "busy-2", Cwd: "/yalo", LastActivity: at(1)},
		{ID: "closed", Cwd: "/yalo", LastActivity: at(4)},
		{ID: "resumed", Cwd: "/yalo", LastActivity: at(120)},
	}
	markLive(sessions, []procs.LiveProcess{
		{PID: 1, Cwd: "/yalo", SessionID: "busy-1"},
		{PID: 2, Cwd: "/yalo", SessionID: "busy-2"},
		{PID: 3, Cwd: "/yalo", SessionID: "resumed"},
	})
	want := map[string]int{"busy-1": 1, "busy-2": 2, "resumed": 3}
	for _, s := range sessions {
		if pid, ok := want[s.ID]; s.Live != ok || s.LivePID != pid {
			t.Errorf("%s: live=%v pid=%d, want live=%v pid=%d", s.ID, s.Live, s.LivePID, ok, pid)
		}
	}
}

// A process whose session has no transcript yet marks nothing.
func TestMarkLiveNewSessionMarksNothing(t *testing.T) {
	sessions := []domain.SessionSummary{{ID: "old", Cwd: "/yalo", LastActivity: time.Now()}}
	markLive(sessions, []procs.LiveProcess{{PID: 1, Cwd: "/yalo", SessionID: "brand-new"}})
	if sessions[0].Live {
		t.Error("an old session was marked live for a process on a new one")
	}
}

// A process that cannot name its session still gets the folder guess, over
// the sessions no other process claimed.
func TestMarkLiveGuessSkipsClaimedSessions(t *testing.T) {
	now := time.Now()
	sessions := []domain.SessionSummary{
		{ID: "named", Cwd: "/yalo", LastActivity: now},
		{ID: "next", Cwd: "/yalo", LastActivity: now.Add(-time.Minute)},
		{ID: "oldest", Cwd: "/yalo", LastActivity: now.Add(-time.Hour)},
	}
	markLive(sessions, []procs.LiveProcess{
		{PID: 1, Cwd: "/yalo", SessionID: "named"},
		{PID: 2, Cwd: "/yalo"},
	})
	if !sessions[0].Live || sessions[0].LivePID != 1 {
		t.Errorf("named: live=%v pid=%d", sessions[0].Live, sessions[0].LivePID)
	}
	if !sessions[1].Live || sessions[1].LivePID != 2 {
		t.Errorf("next: live=%v pid=%d, want the guess", sessions[1].Live, sessions[1].LivePID)
	}
	if sessions[2].Live {
		t.Error("oldest was marked live")
	}
}
