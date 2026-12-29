package metadata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tempStore(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projects.toml")
	t.Setenv("CLAUDIO_METADATA", path)
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// User groups survive a write of something else, and the group verbs
// keep the membership of each project.
func TestUserGroupsSurviveWrites(t *testing.T) {
	tempStore(t, `
[projects."/home/u/acme-api"]
name = "api"
groups = ["Clients"]

[groups.Clients]
notes = "old"
`)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetName("/home/u/acme-api", "acme api"); err != nil {
		t.Fatal(err)
	}
	again, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := again.ProjectsInGroup("Clients"); len(got) != 1 || got[0] != "/home/u/acme-api" {
		t.Fatalf("members after a write = %v", got)
	}
	if err := again.CreateGroup("Internal"); err != nil {
		t.Fatal(err)
	}
	if err := again.AddToGroup("/home/u/initech-web", "Internal"); err != nil {
		t.Fatal(err)
	}
	if err := again.DeleteGroup("Clients"); err != nil {
		t.Fatal(err)
	}
	last, _ := Load()
	if got := strings.Join(last.GroupNames(), ","); got != "Internal" {
		t.Errorf("groups = %q", got)
	}
	if got := last.ProjectGroups("/home/u/acme-api"); len(got) != 0 {
		t.Errorf("acme-api still in %v after the delete", got)
	}
	if got := last.DisplayName("/home/u/acme-api", "acme-api"); got != "acme api" {
		t.Errorf("the delete dropped the name: %q", got)
	}
}

func TestStarsKeepTheOrderTheyWereGiven(t *testing.T) {
	tempStore(t, `
[sessions.zz-old]
starred = true

[sessions.aa-old]
starred = true
`)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	s.sessions["new-1"] = SessionEntry{Starred: true, StarredAt: 200}
	s.sessions["new-0"] = SessionEntry{Starred: true, StarredAt: 100}
	if got := strings.Join(s.StarredIDs(), " "); got != "aa-old zz-old new-0 new-1" {
		t.Errorf("StarredIDs = %q", got)
	}
	if err := s.ToggleStar("aa-old"); err != nil {
		t.Fatal(err)
	}
	if err := s.ToggleStar("aa-old"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.StarredIDs(), " "); got != "zz-old new-0 new-1 aa-old" {
		t.Errorf("a star given again goes last, got %q", got)
	}
}

func TestShowAllPersists(t *testing.T) {
	tempStore(t, "")
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if all, err := s.ToggleShowAll(); err != nil || !all {
		t.Fatalf("ToggleShowAll = %v, %v", all, err)
	}
	again, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !again.ShowAll() {
		t.Error("show_all was not saved")
	}
}

func TestViewPersists(t *testing.T) {
	tempStore(t, "")
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetView(ViewProjects); err != nil {
		t.Fatal(err)
	}
	again, err := Load()
	if err != nil || again.View() != ViewProjects {
		t.Fatalf("view after reload = %q (err %v)", again.View(), err)
	}
	if err := again.SetView(""); err != nil {
		t.Fatal(err)
	}
	if last, _ := Load(); last.View() != "" {
		t.Fatalf("view after reset = %q", last.View())
	}
}
