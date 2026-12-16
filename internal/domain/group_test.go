package domain

import (
	"sort"
	"testing"
)

const testHome = "/home/u"

func sess(cwd string) SessionSummary {
	return SessionSummary{Cwd: cwd}
}

// groupPaths returns the group keys BuildGroups produced, sorted.
func groupPaths(gs []Group) []string {
	out := make([]string, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.Path)
	}
	sort.Strings(out)
	return out
}

func sessionCount(gs []Group, path string) int {
	for _, g := range gs {
		if g.Path == path {
			return len(g.Sessions)
		}
	}
	return -1
}

func TestBuildGroupsAncestryUnchangedWithoutOwners(t *testing.T) {
	sessions := []SessionSummary{
		sess("/home/u/repo"),
		sess("/home/u/repo/sub"),
		sess("/home/u/other"),
	}
	gs := BuildGroups(sessions, testHome, nil)
	assertPaths(t, gs, "/home/u/other", "/home/u/repo")
	// The sub-dir session is absorbed by its ancestor, not dropped.
	if n := sessionCount(gs, "/home/u/repo"); n != 2 {
		t.Fatalf("repo sessions = %d, want 2", n)
	}
}

// assertPaths fails unless the group keys are exactly want (order-insensitive:
// groupPaths sorts, so pass want sorted).
func assertPaths(t *testing.T, gs []Group, want ...string) {
	t.Helper()
	got := groupPaths(gs)
	if len(got) != len(want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("groups = %v, want %v", got, want)
		}
	}
}

// An owned path routes to its owner even though the two are siblings that
// ancestry grouping could never join.
func TestBuildGroupsOwnerAdoptsSibling(t *testing.T) {
	sessions := []SessionSummary{
		sess("/home/u/ws/alpha"),
		sess("/home/u/ws/beta"),
	}
	owner := map[string]string{"/home/u/ws/beta": "/home/u/ws/alpha"}
	gs := BuildGroups(sessions, testHome, owner)
	assertPaths(t, gs, "/home/u/ws/alpha")
	if n := sessionCount(gs, "/home/u/ws/alpha"); n != 2 {
		t.Fatalf("alpha sessions = %d, want 2", n)
	}
}

// The regression this field exists for: a parent carrying a session of its
// own swallows every project beneath it. Adopting the parent removes it from
// the absorbing set, so the children surface as their own rows.
func TestBuildGroupsOwnedParentStopsAbsorbing(t *testing.T) {
	sessions := []SessionSummary{
		sess("/home/u/ws"),
		sess("/home/u/ws/alpha"),
		sess("/home/u/ws/alpha/nested"),
		sess("/home/u/ws/beta"),
		sess("/home/u/ws/gamma"),
	}

	// Before: everything collapses into /home/u/ws.
	assertPaths(t, BuildGroups(sessions, testHome, nil), "/home/u/ws")

	owner := map[string]string{
		"/home/u/ws":      "/home/u/ws/alpha",
		"/home/u/ws/beta": "/home/u/ws/alpha",
	}
	gs := BuildGroups(sessions, testHome, owner)
	assertPaths(t, gs, "/home/u/ws/alpha", "/home/u/ws/gamma")
	// alpha keeps its own session, the nested descendant, the adopted
	// parent and the adopted sibling.
	if n := sessionCount(gs, "/home/u/ws/alpha"); n != 4 {
		t.Fatalf("alpha sessions = %d, want 4", n)
	}
	if n := sessionCount(gs, "/home/u/ws/gamma"); n != 1 {
		t.Fatalf("gamma sessions = %d, want 1", n)
	}
}

// With HOME moved elsewhere (scripts/try.sh level 2), the account's own
// home still stops the walk, so a session started there does not swallow
// every project below it.
func TestBuildGroupsStopsAtTheAccountHome(t *testing.T) {
	sessions := []SessionSummary{
		sess("/home/u"),
		sess("/home/u/clients/acme"),
		sess("/home/u/clients/initech"),
	}
	assertPaths(t, BuildGroups(sessions, "/tmp/sandbox/home", nil), "/home/u")
	assertPaths(t, BuildGroups(sessions, "/tmp/sandbox/home", nil, "/home/u"),
		"/home/u", "/home/u/clients/acme", "/home/u/clients/initech")
}
