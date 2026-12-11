package activity

import (
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/domain"
)

var now = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

const day = 24 * time.Hour

func session(id string, last time.Duration) domain.SessionSummary {
	return domain.SessionSummary{ID: id, LastActivity: ago(last)}
}

func ids(p Project) []string {
	var out []string
	for _, e := range p.Entries {
		if e.Session != nil {
			out = append(out, e.Session.ID)
		} else {
			out = append(out, "board:"+e.Board.Name)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBuildKeepsOpenStarredAndRecent(t *testing.T) {
	old := session("old", 10*day)
	recent := session("recent", 2*day)
	live := session("live", 30*day)
	live.Live = true
	starred := session("starred", 40*day)
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{old, recent, live, starred}}}

	got := Build(groups, Options{Now: now, Days: 3, Starred: map[string]bool{"starred": true}})
	if len(got) != 1 {
		t.Fatalf("projects = %d, want 1", len(got))
	}
	if want := []string{"live", "recent", "starred"}; !equal(ids(got[0]), want) {
		t.Fatalf("entries = %v, want %v (open first, then newest)", ids(got[0]), want)
	}
	if got[0].Entries[2].Star != 1 {
		t.Fatalf("starred session has key %d, want 1", got[0].Entries[2].Star)
	}
}

func TestBuildZeroDaysShowsOnlyOpenAndStarred(t *testing.T) {
	recent := session("recent", time.Hour)
	working := session("working", 5*day)
	working.Live = true
	working.Status = domain.StatusWorking
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{recent, working}}}

	got := Build(groups, Options{Now: now, Days: 0})
	if len(got) != 1 || !equal(ids(got[0]), []string{"working"}) {
		t.Fatalf("got %+v, want only the working session", got)
	}
}

func TestBuildDropsProjectsWithNothingToShow(t *testing.T) {
	groups := []domain.Group{
		{Path: "/w/quiet", Sessions: []domain.SessionSummary{session("q", 9*day)}},
		{Path: "/w/busy", Sessions: []domain.SessionSummary{session("b", time.Hour)}},
	}
	got := Build(groups, Options{Now: now, Days: 3})
	if len(got) != 1 || got[0].Path != "/w/busy" {
		t.Fatalf("got %+v, want only /w/busy", got)
	}
}

func TestBuildPutsProjectsWithOpenSessionsFirst(t *testing.T) {
	open := session("o", 2*day)
	open.Live = true
	groups := []domain.Group{
		{Path: "/w/newer", Sessions: []domain.SessionSummary{session("n", time.Minute)}},
		{Path: "/w/open", Sessions: []domain.SessionSummary{open}},
	}
	got := Build(groups, Options{Now: now, Days: 3})
	if len(got) != 2 || got[0].Path != "/w/open" || got[1].Path != "/w/newer" {
		t.Fatalf("order = %v, want /w/open then /w/newer", []string{got[0].Path, got[1].Path})
	}
}

func TestBuildStarNumbersFollowDisplayOrder(t *testing.T) {
	var ss []domain.SessionSummary
	starred := map[string]bool{}
	for i := 0; i < 11; i++ {
		id := string(rune('a' + i))
		ss = append(ss, session(id, time.Duration(i)*time.Hour))
		starred[id] = true
	}
	groups := []domain.Group{{Path: "/w/acme", Sessions: ss}}
	got := Build(groups, Options{Now: now, Days: 3, Starred: starred})
	for i, e := range got[0].Entries {
		want := i + 1
		if want > MaxStars {
			want = 0
		}
		if e.Star != want || !e.Starred {
			t.Fatalf("entry %d (%s): star %d starred %v, want %d true", i, e.Session.ID, e.Star, e.Starred, want)
		}
	}
}

func TestBuildPlacesRecentBoardsUnderEachProject(t *testing.T) {
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{session("a", time.Hour)}}}
	boards := []Board{
		{Name: "sprint-42", Projects: []string{"/w/acme", "/w/globex", "/w/acme"}, Sessions: 3, SavedAt: ago(2 * time.Hour)},
		{Name: "stale", Projects: []string{"/w/acme"}, SavedAt: ago(20 * day)},
	}
	got := Build(groups, Options{Now: now, Days: 3, Boards: boards})
	if len(got) != 2 {
		t.Fatalf("projects = %d, want 2", len(got))
	}
	if want := []string{"a", "board:sprint-42"}; !equal(ids(got[0]), want) {
		t.Fatalf("acme entries = %v, want %v", ids(got[0]), want)
	}
	if got[1].Path != "/w/globex" || !equal(ids(got[1]), []string{"board:sprint-42"}) {
		t.Fatalf("second project = %s %v, want /w/globex with the board", got[1].Path, ids(got[1]))
	}
	if k1, k2 := got[0].Entries[1].Key(got[0].Path), got[1].Entries[0].Key(got[1].Path); k1 == k2 {
		t.Fatalf("a board under two projects has one key %q for both", k1)
	}
	if c := Count(got); c.Boards != 1 || c.Sessions != 1 {
		t.Fatalf("counts = %+v, want 1 board and 1 session", c)
	}
}

func TestCount(t *testing.T) {
	mk := func(id, st string) domain.SessionSummary {
		s := session(id, time.Minute)
		s.Live = true
		s.Status = st
		return s
	}
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{
		mk("w", domain.StatusWaiting), mk("k", domain.StatusWorking), mk("d", domain.StatusDone),
		mk("i", ""), session("closed", time.Hour),
	}}}
	c := Count(Build(groups, Options{Now: now, Days: 3}))
	want := Counts{Waiting: 1, Working: 1, Done: 1, Open: 4, Sessions: 5}
	if c != want {
		t.Fatalf("counts = %+v, want %+v", c, want)
	}
}
