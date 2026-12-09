package migrate

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/procs"
	"github.com/matiri132/claudio/internal/titles"
)

// Dir holds plans and logs of applied migrations.
func Dir() string { return filepath.Join(pathutil.CacheDir(), "migrate") }

// DefaultPlan is where a plan is written when no file is given.
func DefaultPlan() string { return filepath.Join(Dir(), "plan.txt") }

// commentSep separates a plan line from its trailing comment. Two spaces
// before the # so a title that contains "#" survives.
const commentSep = "  # "

// WritePlan renders the editable plan.
func WritePlan(w io.Writer, cands []Candidate, since, now time.Time) error {
	b := &strings.Builder{}
	fmt.Fprintf(b, "# claudio migrate plan, generated %s\n", now.Format("2006-01-02 15:04"))
	fmt.Fprintf(b, "# Sessions with activity since %s.\n", since.Format("2006-01-02"))
	b.WriteString("#\n# One line per session:  <session id> = <title>\n")
	b.WriteString("# Edit a title, or delete the line (or put # in front) to leave that session as it is.\n")
	b.WriteString("# Leading issue keys become the session's tickets; the rest is the summary.\n")
	b.WriteString("# Apply with:  claudio migrate --apply <this file>\n")

	section := func(title string, filter func(Candidate) bool, commented bool) {
		var lines []string
		client := ""
		for _, c := range cands {
			if !filter(c) {
				continue
			}
			if c.Client != client {
				client = c.Client
				lines = append(lines, "", "## "+client)
			}
			title := c.Proposed
			switch c.Status {
			case StatusKeep:
				title = c.Current
			case StatusEmpty:
				title = "(nothing to estimate: no prompt, no generated title)"
			}
			note := []string{}
			if c.Status == StatusPropose || c.Status == StatusSummary {
				conf := c.Confidence
				if conf == ConfidenceNone {
					conf = "no ticket found"
				}
				note = append(note, conf)
				if e := c.EvidenceNote(); e != "" {
					note = append(note, e)
				}
			}
			note = append(note, c.LastActivity.Format("2006-01-02"), fmt.Sprintf("%d prompts", c.Prompts))
			prefix := ""
			if commented {
				prefix = "# "
			}
			lines = append(lines, prefix+c.SessionID+" = "+title+commentSep+strings.Join(note, " · "))
		}
		if len(lines) == 0 {
			return
		}
		b.WriteString("\n\n# ===== " + title + " =====")
		b.WriteString(strings.Join(lines, "\n") + "\n")
	}
	section("PROPOSED: applied with --apply", func(c Candidate) bool { return c.Status == StatusPropose }, false)
	section("NO TICKET FOUND: they keep the title Claude generated (remove the # and add keys to give one a title)", func(c Candidate) bool { return c.Status == StatusSummary }, true)
	section("ALREADY TITLED: left as they are (remove the # to change one)", func(c Candidate) bool { return c.Status == StatusKeep }, true)
	section("NOTHING TO ESTIMATE", func(c Candidate) bool { return c.Status == StatusEmpty }, true)
	_, err := io.WriteString(w, b.String())
	return err
}

// ParsePlan reads a plan, edited or not, into session id → title.
func ParsePlan(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, commentSep); i >= 0 {
			line = line[:i]
		}
		id, title, ok := strings.Cut(line, "=")
		id, title = strings.TrimSpace(id), titles.Normalize(title)
		if !ok || id == "" || strings.ContainsAny(id, `/\ `) {
			return nil, fmt.Errorf("line %d: expected \"<session id> = <title>\"", n)
		}
		if title == "" {
			return nil, fmt.Errorf("line %d: empty title for %s (delete the line to skip the session)", n, id)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("line %d: session %s appears twice", n, id)
		}
		out[id] = title
	}
	return out, sc.Err()
}

// Result of applying one session.
type Result struct {
	SessionID string
	Previous  string
	Title     string
	Outcome   titles.Outcome // Written or Deferred
	Err       error
}

// Apply gives each session of the plan its title, exactly as :title does:
// written to the transcript when the session is not running, kept pending
// until it stops otherwise. A session is treated as running when a claude
// process works in its folder: conservative, so a transcript in use is never
// written to.
func Apply(root string, plan map[string]string) ([]Result, error) {
	files, err := claudefs.ListJSONLs(root)
	if err != nil {
		return nil, err
	}
	pathOf := map[string]string{}
	for _, f := range files {
		pathOf[strings.TrimSuffix(filepath.Base(f), ".jsonl")] = f
	}
	busy := map[string]bool{}
	if live, err := procs.FindLiveProcesses(); err == nil {
		for _, p := range live {
			busy[claudefs.EncodeProjectDir(p.Cwd)] = true
		}
	}
	var out []Result
	for id, title := range plan {
		r := Result{SessionID: id, Title: title}
		path, ok := pathOf[id]
		if !ok {
			r.Err = fmt.Errorf("no transcript for this session")
			out = append(out, r)
			continue
		}
		prev, _ := titles.LastCustomTitle(path)
		r.Previous = titles.Effective(id, prev)
		running := busy[filepath.Base(filepath.Dir(path))]
		r.Outcome, r.Err = titles.Set(id, path, title, running)
		out = append(out, r)
	}
	return out, nil
}

// WriteLog records what was applied and what each session had before, so a
// change can be undone by hand with :title.
func WriteLog(results []Result, now time.Time) (string, error) {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(Dir(), "applied-"+now.Format("20060102-150405")+".txt")
	b := &strings.Builder{}
	fmt.Fprintf(b, "# claudio migrate --apply, %s\n# session id | before | after | outcome\n", now.Format(time.RFC3339))
	for _, r := range results {
		outcome := "written"
		switch {
		case r.Err != nil:
			outcome = "error: " + r.Err.Error()
		case r.Outcome == titles.Deferred:
			outcome = "pending until the session stops"
		}
		before := r.Previous
		if before == "" {
			before = "(none)"
		}
		fmt.Fprintf(b, "%s | %s | %s | %s\n", r.SessionID, before, r.Title, outcome)
	}
	return path, os.WriteFile(path, []byte(b.String()), 0o600)
}
