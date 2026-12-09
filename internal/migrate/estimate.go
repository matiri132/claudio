// Package migrate brings existing sessions into claudio's identity scheme:
// a title of the form "<TICKET>.. <summary>", from which claudio derives the
// tickets, the window header and the status line badge.
//
// Sessions written before that scheme rarely have a title of their own. This
// package estimates one from what the session contains: the issue keys the
// person typed, the ones passed to issue-tracker tools, folders named after a
// ticket and the git branch; and, for the summary, the title Claude Code
// generated for the conversation.
//
// Estimating is read-only. Applying a plan is a separate step that writes
// titles the same way :title does.
package migrate

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/titles"
	"github.com/matiri132/claudio/internal/transcript"
)

var keyRe = regexp.MustCompile(`\b[A-Z][A-Z0-9]{1,9}-[0-9]{1,7}\b`)

// Evidence counts the mentions of one issue key by source.
type Evidence struct {
	User   int // typed by the person
	Tool   int // passed to an issue-tracker tool, or a folder named after it
	Branch int // in the git branch
	Other  int // anywhere else: Claude's replies, file contents, commands
}

// Score weights the sources by how reliably they name the session's ticket.
// Claude's replies and file contents are ignored: they echo examples,
// instructions and data, not what the session is about.
func (e Evidence) Score() int { return 3*e.User + e.Tool + 5*e.Branch }

// Status of a session in a plan.
const (
	StatusPropose = "propose" // a title with tickets is proposed
	StatusSummary = "summary" // no ticket found; only a summary could be proposed
	StatusKeep    = "keep"    // the session already has a title of its own
	StatusEmpty   = "empty"   // nothing to build a title from
)

// Confidence of the proposed tickets.
const (
	ConfidenceHigh   = "high"
	ConfidenceMedium = "medium"
	ConfidenceNone   = "none" // no ticket proposed, only a summary
)

// Candidate is one session of the plan.
type Candidate struct {
	SessionID    string
	Path         string
	Cwd          string
	Client       string
	LastActivity time.Time
	Prompts      int
	Current      string // the session's own title, if any
	Generated    string // the title Claude Code generated
	Tickets      []string
	Summary      string
	Proposed     string
	Confidence   string
	Status       string
	Evidence     map[string]Evidence
}

type scanned struct {
	c        Candidate
	evidence map[string]*Evidence
}

// Options of an estimate.
type Options struct {
	Root    string    // Claude projects root
	Since   time.Time // only sessions with activity since then
	Clients config.ClientsConfig
}

// Estimate scans the sessions active since o.Since and proposes a title for
// each one that has none. It does not write anything.
func Estimate(o Options) ([]Candidate, error) {
	files, err := claudefs.ListJSONLs(o.Root)
	if err != nil {
		return nil, err
	}
	var all []scanned
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil || fi.ModTime().Before(o.Since) {
			continue
		}
		s, err := scan(f)
		if err != nil {
			continue
		}
		s.c.Client = clients.Name(o.Clients, s.c.Cwd, filepath.Base(s.c.Cwd))
		all = append(all, s)
	}
	noise := noiseKeys(all)
	out := make([]Candidate, 0, len(all))
	for _, s := range all {
		out = append(out, propose(s, noise))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Client != out[j].Client {
			return out[i].Client < out[j].Client
		}
		return out[i].LastActivity.After(out[j].LastActivity)
	})
	return out, nil
}

// isTrackerTool reports whether a tool talks to an issue tracker, where any
// key in its input is a deliberate reference.
func isTrackerTool(name string) bool {
	n := strings.ToLower(name)
	for _, w := range []string{"jira", "atlassian", "linear", "issue", "ticket"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

// pathFields are the inputs of file tools whose folder names often carry a
// ticket (".../EPICS/ACME-181/notes.md").
var pathFields = []string{"file_path", "notebook_path", "path"}

func scan(path string) (scanned, error) {
	id := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	s := scanned{c: Candidate{SessionID: id, Path: path}, evidence: map[string]*Evidence{}}
	ev := func(k string) *Evidence {
		e, ok := s.evidence[k]
		if !ok {
			e = &Evidence{}
			s.evidence[k] = e
		}
		return e
	}
	var custom, firstPrompt string
	bucket := filepath.Base(filepath.Dir(path))
	err := transcript.Scan(path, func(e transcript.Entry) error {
		if e.Cwd != "" && (s.c.Cwd == "" || claudefs.EncodeProjectDir(e.Cwd) == bucket) {
			s.c.Cwd = e.Cwd
		}
		if !e.Timestamp.IsZero() && e.Timestamp.After(s.c.LastActivity) {
			s.c.LastActivity = e.Timestamp
		}
		switch e.Type {
		case transcript.TypeAITitle:
			s.c.Generated = e.AITitle
		case transcript.TypeCustomTitle:
			custom = e.CustomTitle
		}
		for _, k := range keyRe.FindAllString(strings.ToUpper(e.GitBranch), -1) {
			ev(k).Branch++
		}
		if e.Message == nil || e.IsSidechain || e.IsMeta {
			return nil
		}
		for _, b := range e.Message.Blocks {
			switch {
			case b.Type == transcript.BlockText && e.Type == transcript.TypeUser:
				text := strings.TrimSpace(b.Text)
				// Text Claude Code wrote in the person's name starts with a tag.
				if text == "" || strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[Request interrupted") {
					continue
				}
				s.c.Prompts++
				if firstPrompt == "" {
					firstPrompt = text
				}
				for _, k := range keyRe.FindAllString(text, -1) {
					ev(k).User++
				}
			case b.Type == transcript.BlockToolUse:
				if isTrackerTool(b.Name) {
					for _, k := range keyRe.FindAllString(string(b.Input), -1) {
						ev(k).Tool++
					}
					continue
				}
				for _, f := range pathFields {
					for _, k := range keyRe.FindAllString(b.InputString(f), -1) {
						ev(k).Tool++
					}
				}
				for _, k := range keyRe.FindAllString(string(b.Input), -1) {
					ev(k).Other++
				}
			case b.Type == transcript.BlockText:
				for _, k := range keyRe.FindAllString(b.Text, -1) {
					ev(k).Other++
				}
			}
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	s.c.Current = titles.Effective(id, custom)
	if s.c.Generated == "" && firstPrompt != "" {
		s.c.Generated = summarizePrompt(firstPrompt)
	}
	return s, nil
}

// summarizePrompt keeps the first line's first words: the best summary
// available when Claude Code generated no title.
func summarizePrompt(p string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(p), "\n")
	words := strings.Fields(line)
	// Leading keys become the tickets; they and their separator do not
	// count against the summary's length.
	for len(words) > 0 && (keyRe.MatchString(words[0]) || strings.Trim(words[0], "-–—:|·#") == "") {
		words = words[1:]
	}
	if len(words) > 8 {
		words = words[:8]
	}
	return strings.TrimRight(strings.Join(words, " "), ".,:;!?")
}

// noiseKeys are keys the person never typed or looked up in any scanned
// session but that show up in a quarter or more of them: examples from
// instructions or skills that Claude repeats everywhere.
func noiseKeys(all []scanned) map[string]bool {
	seen := map[string]int{}
	deliberate := map[string]bool{}
	for _, s := range all {
		for k, e := range s.evidence {
			seen[k]++
			if e.User > 0 || e.Branch > 0 {
				deliberate[k] = true
			}
		}
	}
	noise := map[string]bool{}
	limit := len(all) / 4
	if limit < 3 {
		limit = 3
	}
	for k, n := range seen {
		if !deliberate[k] && n >= limit {
			noise[k] = true
		}
	}
	return noise
}

// plausibleKey rejects identifiers that match the issue-key shape but are
// something else: sprint names such as "S3-2026" have a one-letter prefix,
// which issue trackers rarely use.
func plausibleKey(k string) bool {
	prefix, _, _ := strings.Cut(k, "-")
	letters := 0
	for _, r := range prefix {
		if r >= 'A' && r <= 'Z' {
			letters++
		}
	}
	return letters >= 2
}

// minScore is the least evidence for a ticket: typed once, three tool or
// folder references, or the git branch.
const minScore = 3

// maxTickets keeps a title readable; the rest of the keys stay available
// with :ticket add.
const maxTickets = 3

func propose(s scanned, noise map[string]bool) Candidate {
	c := s.c
	c.Evidence = map[string]Evidence{}
	type scored struct {
		key   string
		score int
	}
	var keys []scored
	total := 0
	for k, e := range s.evidence {
		c.Evidence[k] = *e
		if noise[k] || e.Score() == 0 || !plausibleKey(k) {
			continue
		}
		keys = append(keys, scored{k, e.Score()})
		total += e.Score()
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].score != keys[j].score {
			return keys[i].score > keys[j].score
		}
		return keys[i].key < keys[j].key
	})

	c.Confidence = ConfidenceNone
	if len(keys) > 0 && keys[0].score >= minScore {
		share := float64(keys[0].score) / float64(total)
		typed := s.evidence[keys[0].key].User
		switch {
		case share >= 0.5:
			c.Confidence = ConfidenceHigh
		// A key the person typed several times names the work even when
		// the session touched many tickets.
		case share >= 0.25 || typed >= 2:
			c.Confidence = ConfidenceMedium
		}
	}
	if c.Confidence != ConfidenceNone {
		// Keys close to the leading one belong to the same work.
		for _, k := range keys {
			if len(c.Tickets) == maxTickets || float64(k.score) < 0.4*float64(keys[0].score) {
				break
			}
			c.Tickets = append(c.Tickets, k.key)
		}
	}

	c.Summary = titles.Normalize(c.Generated)
	if _, rest := titles.Parse(c.Summary); rest != "" {
		c.Summary = rest // a generated title that starts with keys
	}
	// "YALO-307 - Validar …" leaves "- Validar …" once the key is taken.
	c.Summary = strings.TrimLeft(c.Summary, "-–—:|·# ")
	c.Proposed = titles.Format(c.Tickets, c.Summary)
	switch {
	case c.Current != "":
		c.Status = StatusKeep
	case c.Summary == "" && len(c.Tickets) == 0:
		c.Status = StatusEmpty
	case len(c.Tickets) == 0:
		// Writing the generated title as the session's own would add
		// nothing and stop Claude from updating it.
		c.Status = StatusSummary
	default:
		c.Status = StatusPropose
	}
	return c
}

// EvidenceNote says where the main ticket was found, for the plan:
// "typed 3, tool/folder 12".
func (c Candidate) EvidenceNote() string {
	if len(c.Tickets) == 0 {
		return ""
	}
	e := c.Evidence[c.Tickets[0]]
	var parts []string
	if e.User > 0 {
		parts = append(parts, "typed "+strconv.Itoa(e.User))
	}
	if e.Tool > 0 {
		parts = append(parts, "tool/folder "+strconv.Itoa(e.Tool))
	}
	if e.Branch > 0 {
		parts = append(parts, "branch "+strconv.Itoa(e.Branch))
	}
	return strings.Join(parts, ", ")
}
