// Package usage computes token totals from Claude Code transcripts: for one
// session, and per calendar day across a whole projects root.
//
// Claude Code writes one transcript line per content block of an assistant
// message and repeats the same usage on each of them, so adding up lines
// counts a message several times. Everything here counts one usage per
// distinct message id.
package usage

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/matiri132/claudio/internal/transcript"
)

// syntheticModel marks turns Claude Code generates locally (API errors,
// compaction summaries). They never reached the API, so they are not spend.
const syntheticModel = "<synthetic>"

// Totals is a sum of token usage over a set of distinct assistant messages.
type Totals struct {
	Input, Output, CacheRead, CacheCreation int
	Messages                                int // distinct assistant messages counted
}

// Total is the sum of the four token classes.
func (t Totals) Total() int {
	return t.Input + t.Output + t.CacheRead + t.CacheCreation
}

// Add accumulates o into t.
func (t *Totals) Add(o Totals) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheRead += o.CacheRead
	t.CacheCreation += o.CacheCreation
	t.Messages += o.Messages
}

func (t *Totals) addUsage(u transcript.Usage) {
	t.Input += u.InputTokens
	t.Output += u.OutputTokens
	t.CacheRead += u.CacheReadInputTokens
	t.CacheCreation += u.CacheCreationInputTokens
	t.Messages++
}

// record is one distinct assistant message of one file.
type record struct {
	id    string
	ts    time.Time // zero when no line of the message carried a timestamp
	usage transcript.Usage
}

// readRecords returns the distinct billable assistant messages of a
// transcript, in order of first appearance. When the scan fails midway the
// records read so far are returned together with the error.
func readRecords(path string) ([]record, error) {
	var recs []record
	index := map[string]int{}
	err := transcript.Scan(path, func(e transcript.Entry) error {
		m := e.Message
		if e.Type != transcript.TypeAssistant || m == nil || m.ID == "" || m.Model == syntheticModel {
			return nil
		}
		i, seen := index[m.ID]
		if !seen {
			index[m.ID] = len(recs)
			recs = append(recs, record{id: m.ID, ts: e.Timestamp, usage: m.Usage})
			return nil
		}
		// Later lines of a message carry its final numbers, so the last
		// one wins. A line without a timestamp must not erase a known one.
		recs[i].usage = m.Usage
		if !e.Timestamp.IsZero() {
			recs[i].ts = e.Timestamp
		}
		return nil
	})
	return recs, err
}

// Session returns the deduplicated totals of one transcript. Sidechain
// (subagent) messages are included: they are real spend.
func Session(path string) (Totals, error) {
	recs, err := readRecords(path)
	var t Totals
	for _, r := range recs {
		t.addUsage(r.usage)
	}
	return t, err
}

// Scanner computes per-day totals over a Claude projects root and remembers
// what it already read, so calling it every few seconds from a UI is cheap.
// It is safe for concurrent use.
type Scanner struct {
	root string

	mu    sync.Mutex
	files map[string]cachedFile

	// onRead, when set, is called with the path of every file that is
	// actually parsed. Tests use it to prove the cache avoids re-reads.
	onRead func(path string)
}

type cachedFile struct {
	size    int64
	modTime time.Time
	records []record
}

// NewScanner returns a Scanner over root, normally ~/.claude/projects.
func NewScanner(root string) *Scanner {
	return &Scanner{root: root, files: map[string]cachedFile{}}
}

// Day returns the totals of every assistant message whose timestamp falls
// on the calendar day of day, in day's location (callers pass time.Now()
// for "today"). A message id present in several files is counted once.
//
// Unreadable files and directories are skipped; a missing root yields zero
// totals and a nil error.
func (s *Scanner) Day(day time.Time) (Totals, error) {
	loc := day.Location()
	y, m, d := day.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)

	s.mu.Lock()
	defer s.mu.Unlock()

	// byID holds the winning record per message id among those of the
	// requested day. WalkDir visits in lexical order, so which copy wins
	// is deterministic.
	byID := map[string]transcript.Usage{}
	present := map[string]struct{}{}

	_ = filepath.WalkDir(s.root, func(path string, de fs.DirEntry, err error) error {
		if err != nil || de == nil {
			// Unreadable directory (or missing root): skip it, keep walking.
			return nil
		}
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".jsonl") {
			return nil
		}
		fi, err := os.Stat(path)
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		present[path] = struct{}{}

		cf, cached := s.files[path]
		switch {
		case cached && cf.size == fi.Size() && cf.modTime.Equal(fi.ModTime()):
			// Unchanged since the last read.
		case !cached && fi.ModTime().Before(start):
			// Last written before the day began: it cannot hold messages
			// of that day, so it is not worth opening.
			return nil
		default:
			if s.onRead != nil {
				s.onRead(path)
			}
			recs, err := readRecords(path)
			if err != nil && recs == nil {
				// Could not be read at all: drop any stale copy and try
				// again on the next call.
				delete(s.files, path)
				return nil
			}
			// Size and mtime come from the stat taken before reading: if
			// the file grew meanwhile, the next call sees the difference
			// and reads it again.
			cf = cachedFile{size: fi.Size(), modTime: fi.ModTime(), records: recs}
			s.files[path] = cf
		}

		for _, r := range cf.records {
			if r.ts.IsZero() {
				continue
			}
			ry, rm, rd := r.ts.In(loc).Date()
			if ry == y && rm == m && rd == d {
				byID[r.id] = r.usage
			}
		}
		return nil
	})

	for path := range s.files {
		if _, ok := present[path]; !ok {
			delete(s.files, path)
		}
	}

	var t Totals
	for _, u := range byID {
		t.addUsage(u)
	}
	return t, nil
}
