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

	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, Starred: map[string]bool{"starred": true}})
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

func TestBuildWithoutClosedShowsOnlyOpenAndStarred(t *testing.T) {
	recent := session("recent", time.Hour)
	working := session("working", 5*day)
	working.Live = true
	working.Status = domain.StatusWorking
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{recent, working}}}

	got := Build(groups, Options{Now: now})
	if len(got) != 1 || !equal(ids(got[0]), []string{"working"}) {
		t.Fatalf("got %+v, want only the working session", got)
	}
}

func TestBuildDropsProjectsWithNothingToShow(t *testing.T) {
	groups := []domain.Group{
		{Path: "/w/quiet", Sessions: []domain.SessionSummary{session("q", 9*day)}},
		{Path: "/w/busy", Sessions: []domain.SessionSummary{session("b", time.Hour)}},
	}
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day})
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
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day})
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
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, Starred: starred})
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

func TestBuildPlacesBoardsUnderEachProject(t *testing.T) {
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{session("a", time.Hour)}}}
	boards := []Board{
		{Name: "sprint-42", Projects: []string{"/w/acme", "/w/globex", "/w/acme"}, Sessions: 3, SavedAt: ago(2 * time.Hour)},
	}
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, Boards: boards})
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
	c := Count(Build(groups, Options{Now: now, ClosedFor: 3 * day}))
	want := Counts{Waiting: 1, Working: 1, Done: 1, Open: 4, Sessions: 5}
	if c != want {
		t.Fatalf("counts = %+v, want %+v", c, want)
	}
}

// An open session idle longer than OpenIdle leaves the panel, unless it
// is starred; 0 keeps every open session.
func TestBuildDropsIdleOpenSessions(t *testing.T) {
	busy := session("busy", time.Hour)
	busy.Live = true
	idle := session("idle", 12*day)
	idle.Live, idle.Status = true, domain.StatusDone
	keep := session("keep", 12*day)
	keep.Live = true
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{busy, idle, keep}}}
	starred := map[string]bool{"keep": true}

	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, OpenIdle: 7 * day, Starred: starred})
	if want := []string{"busy", "keep"}; len(got) != 1 || !equal(ids(got[0]), want) {
		t.Fatalf("open idle 7d: got %v, want %v", got, want)
	}
	got = Build(groups, Options{Now: now, ClosedFor: 3 * day, Starred: starred})
	if want := []string{"busy", "idle", "keep"}; len(got) != 1 || !equal(ids(got[0]), want) {
		t.Fatalf("no open idle limit: got %v, want %v", got, want)
	}
}

// HideStarred lists starred sessions only when open or recent, and the
// number keys go to those.
func TestBuildHideStarred(t *testing.T) {
	old := session("old", 30*day)
	fresh := session("fresh", time.Hour)
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{old, fresh}}}
	starred := map[string]bool{"old": true, "fresh": true}
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, HideStarred: true, Starred: starred})
	if len(got) != 1 || !equal(ids(got[0]), []string{"fresh"}) || got[0].Entries[0].Star != 1 {
		t.Fatalf("got %+v, want only fresh, with key 1", got)
	}
}

// Every board listed shows, whatever ClosedFor says: the boards feature
// forgets the old ones itself.
func TestBuildBoardsByState(t *testing.T) {
	groups := []domain.Group{{Path: "/w/acme", Sessions: []domain.SessionSummary{session("a", time.Hour)}}}
	boards := []Board{
		{Name: "open", Projects: []string{"/w/acme"}, State: "open", SavedAt: ago(20 * day)},
		{Name: "suspended", Projects: []string{"/w/acme"}, State: "suspended", SavedAt: ago(5 * day)},
	}
	for _, closedFor := range []time.Duration{2 * time.Hour, 3 * day} {
		got := Build(groups, Options{Now: now, ClosedFor: closedFor, Boards: boards})
		if want := []string{"a", "board:suspended", "board:open"}; !equal(ids(got[0]), want) { // newest save first
			t.Fatalf("ClosedFor %v: %v, want %v", closedFor, ids(got[0]), want)
		}
	}
}

// A board that spans two projects shows under both and counts once.
func TestBuildSavedBoardsAndSharedBoards(t *testing.T) {
	groups := []domain.Group{
		{Path: "/w/acme", Sessions: []domain.SessionSummary{session("a", time.Hour)}},
		{Path: "/w/globex", Sessions: []domain.SessionSummary{session("g", time.Hour)}},
	}
	boards := []Board{
		{ID: "1", Name: "old saved", Projects: []string{"/w/acme"}, State: "closed", Saved: true, SavedAt: ago(40 * day)},
		{ID: "3", Name: "shared", Projects: []string{"/w/acme", "/w/globex"}, State: "open", SavedAt: ago(time.Minute)},
	}
	got := Build(groups, Options{Now: now, ClosedFor: 3 * day, Boards: boards})
	byPath := map[string][]string{}
	for _, p := range got {
		byPath[p.Path] = ids(p)
	}
	if want := []string{"a", "board:shared", "board:old saved"}; !equal(byPath["/w/acme"], want) {
		t.Errorf("acme = %v, want %v", byPath["/w/acme"], want)
	}
	if want := []string{"g", "board:shared"}; !equal(byPath["/w/globex"], want) {
		t.Errorf("globex = %v, want %v", byPath["/w/globex"], want)
	}
	if c := Count(got); c.Boards != 2 {
		t.Errorf("boards counted = %d, want 2", c.Boards)
	}
}
