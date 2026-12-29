package tree

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/domain"
)

var now = time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

// desk: client acme with two projects, client initech with one, and
// globex-infra outside every client root.
func desk() []domain.Group {
	s := func(id, cwd, title, status string, live bool, last time.Duration) domain.SessionSummary {
		return domain.SessionSummary{ID: id, Cwd: cwd, Title: title, Status: status, Live: live, LastActivity: ago(last)}
	}
	sessions := []domain.SessionSummary{
		s("a1", "/u/clients/acme/api", "ACME-118 nightly ETL", domain.StatusWorking, true, time.Minute),
		s("a2", "/u/clients/acme/api", "ACME-130 rotate TLS", domain.StatusWaiting, true, 2*time.Minute),
		s("a3", "/u/clients/acme/api", "explore flaky tests", "", false, 26*time.Hour),
		s("a4", "/u/clients/acme/api", "old spike", "", false, 20*24*time.Hour),
		s("i1", "/u/clients/acme/infra", "vpc peering", "", false, 10*24*time.Hour),
		s("w1", "/u/clients/initech/web", "WEB-42 landing page", domain.StatusDone, true, 2*time.Minute),
		s("g1", "/u/globex-infra", "OPS-7 terraform state", "", false, 30*24*time.Hour),
	}
	sessions[0].Tickets = []string{"ACME-118"}
	return domain.BuildGroups(sessions, "/u", nil)
}

func opts() Options {
	return Options{
		Now:       now,
		ClosedFor: 3 * 24 * time.Hour,
		Starred:   []string{"g1"},
		ClientOf: func(path string) string {
			rel, err := filepath.Rel("/u/clients", path)
			if err != nil || strings.HasPrefix(rel, "..") {
				return ""
			}
			return strings.Split(rel, "/")[0]
		},
		NameOf: filepath.Base,
	}
}

// outline draws the rows as indented keys, folded rows marked with +.
func outline(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Repeat("  ", r.Depth))
		if r.Expandable && !r.Expanded {
			b.WriteString("+")
		}
		b.WriteString(r.Key)
		b.WriteString("\n")
	}
	return b.String()
}

func TestNowListsOpenRecentAndPinned(t *testing.T) {
	got := outline(Build(desk(), opts()))
	want := `sec:pinned
  pin:g1
c:acme
  p:/u/clients/acme/api
    s:a2
    s:a1
    s:a3
c:initech
  p:/u/clients/initech/web
    s:w1
+sec:history
`
	if got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
}

func TestHistoryHoldsTheRest(t *testing.T) {
	o := opts()
	o.Expanded = map[string]bool{HistoryKey: true}
	rows := Build(desk(), o)
	got := outline(rows)
	// The history groups like the main part, newest first; its projects
	// start folded.
	want := `  h:c:acme
    +h:p:/u/clients/acme/infra
    +h:p:/u/clients/acme/api
  +h:p:/u/globex-infra
`
	if !strings.HasSuffix(got, "sec:history\n"+want) {
		t.Errorf("rows:\n%s\nwant to end with history:\n%s", got, want)
	}
	if h := rows[Index(rows, HistoryKey)]; h.Sessions != 3 {
		t.Errorf("history counts %d sessions, want 3", h.Sessions)
	}
}

func TestAllListsEverySessionAndFoldsQuietProjects(t *testing.T) {
	o := opts()
	o.All = true
	got := outline(Build(desk(), o))
	want := `sec:pinned
  pin:g1
c:acme
  p:/u/clients/acme/api
    s:a2
    s:a1
    s:a3
    s:a4
  +p:/u/clients/acme/infra
c:initech
  p:/u/clients/initech/web
    s:w1
+p:/u/globex-infra
`
	if got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
}

func TestOrderFollowsUrgency(t *testing.T) {
	groups := desk()
	// initech's session now waits: initech goes first.
	for gi := range groups {
		for si := range groups[gi].Sessions {
			if groups[gi].Sessions[si].ID == "w1" {
				groups[gi].Sessions[si].Status = domain.StatusWaiting
			}
			if groups[gi].Sessions[si].ID == "a2" {
				groups[gi].Sessions[si].Status = domain.StatusWorking
			}
		}
	}
	rows := Build(groups, opts())
	if Index(rows, "c:initech") > Index(rows, "c:acme") {
		t.Errorf("a client with a waiting session must come first:\n%s", outline(rows))
	}
}

func TestFilterSearchesEverythingUnfolded(t *testing.T) {
	o := opts()
	o.Filter = "acme-1"
	o.Expanded = map[string]bool{"c:acme": false}
	got := outline(Build(desk(), o))
	want := `c:acme
  p:/u/clients/acme/api
    s:a2
    s:a1
`
	if got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
	o.Filter = "GLOBEX"
	if got := outline(Build(desk(), o)); got != "p:/u/globex-infra\n  s:g1\n" {
		t.Errorf("filter by project name:\n%s", got)
	}
}

func TestFoldingHidesChildren(t *testing.T) {
	o := opts()
	o.Expanded = map[string]bool{"c:acme": false, PinnedKey: false}
	got := outline(Build(desk(), o))
	want := `+sec:pinned
+c:acme
c:initech
  p:/u/clients/initech/web
    s:w1
+sec:history
`
	if got != want {
		t.Errorf("rows:\n%s\nwant:\n%s", got, want)
	}
}

func TestBoardsComeFirstInEachProject(t *testing.T) {
	o := opts()
	o.Boards = []activity.Board{
		{ID: "b1", Name: "acme", Projects: []string{"/u/clients/acme/api", "/u/clients/initech/web"}, SavedAt: ago(time.Hour)},
		{ID: "b2", Name: "spare", Projects: []string{"/u/clients/acme/infra"}, SavedAt: ago(2 * time.Hour)},
	}
	rows := Build(desk(), o)
	got := outline(rows)
	for _, want := range []string{
		"  p:/u/clients/acme/api\n    b:b1@/u/clients/acme/api\n    s:a2\n",
		"  p:/u/clients/initech/web\n    b:b1@/u/clients/initech/web\n    s:w1\n",
		"  p:/u/clients/acme/infra\n    b:b2@/u/clients/acme/infra\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rows:\n%s\nmissing:\n%s", got, want)
		}
	}
}

func TestStarNumbersFollowStarOrder(t *testing.T) {
	o := opts()
	o.Starred = []string{"gone", "w1", "g1"}
	rows := Build(desk(), o)
	if r := rows[Index(rows, "pin:w1")]; r.Star != 1 {
		t.Errorf("w1 star = %d, want 1 (a starred id that no longer exists takes no number)", r.Star)
	}
	if r := rows[Index(rows, "pin:g1")]; r.Star != 2 {
		t.Errorf("g1 star = %d, want 2", r.Star)
	}
	if r := rows[Index(rows, "s:w1")]; r.Star != 1 {
		t.Errorf("w1 keeps its number in its project, got %d", r.Star)
	}
}

func TestHideStarredKeepsOnlyRecentPins(t *testing.T) {
	o := opts()
	o.HideStarred = true
	o.Starred = []string{"g1", "w1"}
	got := outline(Build(desk(), o))
	if strings.Contains(got, "pin:g1") || !strings.Contains(got, "pin:w1") {
		t.Errorf("rows:\n%s", got)
	}
}

func TestCountsAndParents(t *testing.T) {
	rows := Build(desk(), opts())
	acme := rows[Index(rows, "c:acme")]
	// The counts are those of the projects listed: acme-infra is only in
	// the history.
	if acme.Sessions != 4 || acme.Open != 2 || acme.Rank != RankWaiting {
		t.Errorf("acme: %d sessions, %d open, rank %d", acme.Sessions, acme.Open, acme.Rank)
	}
	if r := rows[Index(rows, "s:a1")]; r.Parent != "p:/u/clients/acme/api" || r.Path != "/u/clients/acme/api" {
		t.Errorf("a1 parent %q path %q", r.Parent, r.Path)
	}
}
