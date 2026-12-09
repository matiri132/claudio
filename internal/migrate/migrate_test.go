package migrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/titles"
)

// session writes a transcript under <home>/.claude/projects/<bucket>/<id>.jsonl.
type line map[string]any

func user(text string) line {
	return line{"type": "user", "message": map[string]any{"role": "user", "content": text}}
}
func assistant(text string) line {
	return line{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}}}
}
func tool(name string, input map[string]any) line {
	return line{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t", "name": name, "input": input}}}}
}

func write(t *testing.T, root, cwd, id string, lines ...line) string {
	t.Helper()
	dir := filepath.Join(root, strings.ReplaceAll(cwd, "/", "-"))
	_ = os.MkdirAll(dir, 0o755)
	var b strings.Builder
	for _, l := range lines {
		if _, ok := l["cwd"]; !ok {
			l["cwd"] = cwd
		}
		l["sessionId"] = id
		l["timestamp"] = "2026-12-01T10:00:00Z"
		j, _ := json.Marshal(l)
		b.Write(j)
		b.WriteByte('\n')
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func estimate(t *testing.T, root string) map[string]Candidate {
	t.Helper()
	cands, err := Estimate(Options{Root: root, Since: time.Now().Add(-time.Hour), Clients: config.ClientsConfig{Roots: []string{"~/clientes/*"}}})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Candidate{}
	for _, c := range cands {
		out[c.SessionID] = c
	}
	return out
}

func TestEstimate(t *testing.T) {
	home := testkit.Home(t)
	root := filepath.Join(home, ".claude", "projects")
	acme := filepath.Join(home, "clientes", "acme", "api")

	// Typed key and a Jira lookup: high confidence.
	write(t, root, acme, "s-typed",
		user("Let's finish ACME-118 today"),
		tool("mcp__jira__getJiraIssue", map[string]any{"issueKey": "ACME-118"}),
		assistant("Sure. See also ACME-999 and the example PROJ-123."),
		line{"type": "ai-title", "aiTitle": "Nightly ETL retries"})
	// Several tickets typed often: medium, up to three, the strongest first.
	write(t, root, acme, "s-many",
		user("ACME-1 and ACME-2"), user("ACME-1 again, then ACME-3"), user("ACME-1 ACME-2 ACME-3 ACME-4 ACME-5"),
		line{"type": "ai-title", "aiTitle": "Sprint cleanup"})
	// Folder names count; command text and file contents do not.
	write(t, root, acme, "s-folder",
		tool("Write", map[string]any{"file_path": acme + "/EPICS/ACME-50/notes.md", "content": "ACME-77 ACME-77 ACME-77"}),
		tool("Read", map[string]any{"file_path": acme + "/EPICS/ACME-50/plan.md"}),
		tool("Bash", map[string]any{"command": "echo ACME-88 ACME-88 ACME-88 ACME-88"}),
		tool("Edit", map[string]any{"file_path": acme + "/EPICS/ACME-50/x.md"}),
		line{"type": "ai-title", "aiTitle": "Epic notes"})
	// Git branch.
	write(t, root, acme, "s-branch", line{"type": "user", "gitBranch": "feat/acme-321-login", "message": map[string]any{"role": "user", "content": "fix the login"}})
	// No key at all: summary only, from the generated title.
	write(t, root, acme, "s-none", user("what is this repo?"), line{"type": "ai-title", "aiTitle": "Repo overview"})
	// No generated title: the first prompt, trimmed, with a leading key moved out.
	write(t, root, acme, "s-prompt", user("ACME-307 - Validate the current state of the catalog of services and owners please"))
	// Already titled.
	p := write(t, root, acme, "s-titled", user("x ACME-9"), line{"type": "custom-title", "customTitle": "ACME-9 my own"})
	// Empty.
	write(t, root, acme, "s-empty", line{"type": "summary"})
	// A sprint name that looks like a key, typed many times.
	write(t, root, acme, "s-sprint", user("plan S3-2026 now"), user("S3-2026 again"), line{"type": "ai-title", "aiTitle": "Sprint planning"})
	// Outside every client root: the folder name is the client.
	write(t, root, filepath.Join(home, "development", "tool"), "s-other", user("TOOL-5 bug"), line{"type": "ai-title", "aiTitle": "Bug"})

	got := estimate(t, root)
	check := func(id, status, conf, proposed string) {
		t.Helper()
		c, ok := got[id]
		if !ok {
			t.Fatalf("%s not estimated", id)
		}
		if c.Status != status || c.Confidence != conf || c.Proposed != proposed {
			t.Errorf("%s: status=%s confidence=%s proposed=%q; want %s %s %q (evidence %v)", id, c.Status, c.Confidence, c.Proposed, status, conf, proposed, c.Evidence)
		}
	}
	check("s-typed", StatusPropose, ConfidenceHigh, "ACME-118 Nightly ETL retries")
	check("s-many", StatusPropose, ConfidenceMedium, "ACME-1 ACME-2 ACME-3 Sprint cleanup")
	check("s-folder", StatusPropose, ConfidenceHigh, "ACME-50 Epic notes")
	check("s-branch", StatusPropose, ConfidenceHigh, "ACME-321 fix the login")
	check("s-none", StatusSummary, ConfidenceNone, "Repo overview")
	check("s-prompt", StatusPropose, ConfidenceHigh, "ACME-307 Validate the current state of the catalog of")
	check("s-sprint", StatusSummary, ConfidenceNone, "Sprint planning")
	if c := got["s-titled"]; c.Status != StatusKeep || c.Current != "ACME-9 my own" {
		t.Errorf("titled: %+v", c)
	}
	if got["s-empty"].Status != StatusEmpty {
		t.Errorf("empty: %+v", got["s-empty"])
	}
	if got["s-typed"].Client != "acme" || got["s-other"].Client != "tool" {
		t.Errorf("clients: %q %q", got["s-typed"].Client, got["s-other"].Client)
	}
	_ = p
}

// A key Claude repeats in many sessions without the person ever typing it
// (an example from instructions) is ignored everywhere.
func TestNoiseKeysAreIgnored(t *testing.T) {
	home := testkit.Home(t)
	root := filepath.Join(home, ".claude", "projects")
	for i, id := range []string{"a", "b", "c", "d"} {
		write(t, root, filepath.Join(home, "w", id), id,
			user("work"),
			tool("mcp__jira__search", map[string]any{"jql": "key = NOISE-1"}),
			tool("mcp__jira__search", map[string]any{"jql": "key = NOISE-1"}),
			tool("mcp__jira__search", map[string]any{"jql": "key = NOISE-1"}),
			line{"type": "ai-title", "aiTitle": "Session " + string(rune('A'+i))})
	}
	for id, c := range estimate(t, root) {
		if strings.Contains(c.Proposed, "NOISE-1") {
			t.Errorf("%s proposes the noise key: %q", id, c.Proposed)
		}
	}
}

func TestSinceFilter(t *testing.T) {
	home := testkit.Home(t)
	root := filepath.Join(home, ".claude", "projects")
	old := write(t, root, filepath.Join(home, "w"), "old", user("ACME-1 x"))
	write(t, root, filepath.Join(home, "w"), "new", user("ACME-2 y"))
	past := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(old, past, past)
	if got := estimate(t, root); len(got) != 1 || got["new"].SessionID == "" {
		t.Errorf("only the recent session must be estimated: %v", got)
	}
}

func TestPlanRoundTripAndApply(t *testing.T) {
	home := testkit.Home(t)
	root := filepath.Join(home, ".claude", "projects")
	acme := filepath.Join(home, "clientes", "acme")
	pathA := write(t, root, acme, "aaaa-1", user("ACME-10 do it"), line{"type": "ai-title", "aiTitle": "Do it"})
	write(t, root, acme, "bbbb-2", user("nothing"), line{"type": "ai-title", "aiTitle": "No ticket here"})
	write(t, root, acme, "cccc-3", user("ACME-30 z"), line{"type": "custom-title", "customTitle": "ACME-30 kept"})

	cands, _ := Estimate(Options{Root: root, Since: time.Now().Add(-time.Hour), Clients: config.ClientsConfig{Roots: []string{"~/clientes/*"}}})
	var b strings.Builder
	if err := WritePlan(&b, cands, time.Now().Add(-time.Hour), time.Now()); err != nil {
		t.Fatal(err)
	}
	plan := b.String()
	parsed, err := ParsePlan(strings.NewReader(plan))
	if err != nil {
		t.Fatalf("plan does not parse: %v\n%s", err, plan)
	}
	// Only the session with tickets is applied by default; summary-only and
	// titled sessions are commented out.
	if len(parsed) != 1 || parsed["aaaa-1"] != "ACME-10 Do it" {
		t.Fatalf("parsed = %v\n%s", parsed, plan)
	}

	// The person edits a title and uncomments the summary-only session.
	edited := strings.Replace(plan, "aaaa-1 = ACME-10 Do it", "aaaa-1 = ACME-10 ACME-11 Do it properly", 1)
	edited = strings.Replace(edited, "# bbbb-2 = No ticket here", "bbbb-2 = ACME-20 No ticket here", 1)
	parsed, err = ParsePlan(strings.NewReader(edited))
	if err != nil || len(parsed) != 2 || parsed["bbbb-2"] != "ACME-20 No ticket here" {
		t.Fatalf("edited plan: %v %v\n%s", parsed, err, edited)
	}

	results, err := Apply(root, parsed)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Err != nil || r.Outcome != titles.Written {
			t.Errorf("%s: %v %v", r.SessionID, r.Outcome, r.Err)
		}
	}
	if got, _ := titles.LastCustomTitle(pathA); got != "ACME-10 ACME-11 Do it properly" {
		t.Errorf("title written = %q", got)
	}
	log, err := WriteLog(results, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(log)
	if !strings.Contains(string(data), "aaaa-1 | (none) | ACME-10 ACME-11 Do it properly | written") {
		t.Errorf("log:\n%s", data)
	}

	if _, err := Apply(root, map[string]string{"missing-id": "X-1 y"}); err != nil {
		t.Fatal(err)
	} else if r, _ := Apply(root, map[string]string{"missing-id": "X-1 y"}); r[0].Err == nil {
		t.Error("a session without transcript must be reported")
	}
}

func TestParsePlanErrors(t *testing.T) {
	for _, bad := range []string{
		"no equals sign here",
		"id-1 = ",
		"bad/id = X-1 y",
		"id-1 = A-1 x\nid-1 = A-2 y",
	} {
		if _, err := ParsePlan(strings.NewReader(bad)); err == nil {
			t.Errorf("ParsePlan(%q) accepted", bad)
		}
	}
	got, err := ParsePlan(strings.NewReader("# comment\n\n  id-1 = ACME-1 a # b  # note\n"))
	if err != nil || got["id-1"] != "ACME-1 a # b" {
		t.Errorf("comment handling: %v %v", got, err)
	}
}
