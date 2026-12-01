package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/testkit"
)

const richSession = "11111111-1111-4111-8111-111111111111"

// perMsg is the usage every fixture message carries: 1200 input, 300
// output, 8000 cache read, 500 cache creation (10000 tokens in total).
func perMsg(n int) Totals {
	return Totals{Input: 1200 * n, Output: 300 * n, CacheRead: 8000 * n, CacheCreation: 500 * n, Messages: n}
}

// line builds one assistant transcript line with the fixture usage scaled
// by k. ts may be "" for a line without a timestamp.
func line(id, ts string, k int) string {
	tsField := ""
	if ts != "" {
		tsField = fmt.Sprintf(`"timestamp":%q,`, ts)
	}
	return fmt.Sprintf(`{"sessionId":"s",%s"isSidechain":false,"type":"assistant","message":{"id":%q,"role":"assistant","model":"claude-fable-5-2","content":[{"type":"text","text":"x"}],"usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`,
		tsField, id, 1200*k, 300*k, 8000*k, 500*k) + "\n"
}

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func utcDay(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 12, 0, 0, 0, time.UTC)
}

func mustDay(t *testing.T, s *Scanner, day time.Time) Totals {
	t.Helper()
	got, err := s.Day(day)
	if err != nil {
		t.Fatalf("Day(%s): %v", day.Format(time.DateOnly), err)
	}
	return got
}

// countReads makes the scanner record every file it actually parses.
func countReads(s *Scanner) map[string]int {
	reads := map[string]int{}
	s.onRead = func(path string) { reads[path]++ }
	return reads
}

func TestTotals(t *testing.T) {
	a := perMsg(2)
	a.Add(perMsg(3))
	if a != perMsg(5) {
		t.Errorf("Add = %+v, want %+v", a, perMsg(5))
	}
	if got := a.Total(); got != 50000 {
		t.Errorf("Total = %d, want 50000", got)
	}
}

func TestSessionRichFixture(t *testing.T) {
	// Assistant lines of the fixture, every one with usage
	// 1200 / 300 / 8000 / 500 unless noted:
	//
	//   msg_a1    2 lines (thinking + text)  -> counted once
	//   msg_a2    1 line
	//   msg_a3    1 line
	//   msg_a4    1 line
	//   msg_a5    1 line
	//   msg_side  1 line, sidechain          -> counted, subagents are spend
	//   msg_syn   1 line, model <synthetic>  -> excluded (and all zeros)
	//   msg_a6    1 line
	//   one malformed line                   -> skipped by the reader
	//
	// Summing per line counts 8 usages (a1 twice + a2..a6 + side):
	//   8 x 1200 = 9600, 8 x 300 = 2400, 8 x 8000 = 64000, 8 x 500 = 4000.
	// Deduplicated there are 7 distinct messages:
	//   7 x 1200 = 8400, 7 x 300 = 2100, 7 x 8000 = 56000, 7 x 500 = 3500,
	//   70000 tokens in total, 10000 less than the per-line sum of 80000.
	want := Totals{Input: 8400, Output: 2100, CacheRead: 56000, CacheCreation: 3500, Messages: 7}

	got, err := Session(filepath.Join(testkit.FixturesRoot(), "-home-u-acme-api", richSession+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("Session = %+v, want %+v", got, want)
	}
	if got.Total() != 70000 {
		t.Errorf("Total = %d, want 70000", got.Total())
	}
}

func TestSessionErrors(t *testing.T) {
	got, err := Session(filepath.Join(t.TempDir(), "missing.jsonl"))
	if err == nil {
		t.Error("missing file: want an error")
	}
	if got != (Totals{}) {
		t.Errorf("missing file: totals = %+v, want zero", got)
	}
}

func TestSessionRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	write(t, path,
		// The same message on two lines: the last one carries the final numbers.
		line("msg_1", "2026-11-20T10:00:00Z", 1),
		line("msg_1", "2026-11-20T10:00:01Z", 3),
		// No timestamp: still part of the session.
		line("msg_2", "", 1),
		"{not json\n",
		// No message id: cannot be deduplicated, so it is not counted.
		line("", "2026-11-20T10:00:02Z", 1),
		`{"type":"assistant","timestamp":"2026-11-20T10:00:03Z","message":{"id":"msg_syn","model":"<synthetic>","usage":{"input_tokens":999}}}`+"\n",
		`{"type":"user","timestamp":"2026-11-20T10:00:04Z","message":{"id":"msg_u","role":"user","content":"hi","usage":{"input_tokens":999}}}`+"\n",
		`{"type":"assistant","timestamp":"2026-11-20T10:00:05Z"}`+"\n",
	)
	got, err := Session(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := perMsg(4); got.Input != want.Input || got.Total() != want.Total() || got.Messages != 2 {
		t.Errorf("Session = %+v, want the tokens of %+v over 2 messages", got, want)
	}
}

func TestDayFixtures(t *testing.T) {
	s := NewScanner(testkit.FixturesRoot())
	cases := []struct {
		day  time.Time
		want Totals
	}{
		{utcDay(2026, 11, 20), perMsg(7)}, // session 1111: see TestSessionRichFixture
		{utcDay(2026, 11, 21), perMsg(1)}, // session 2222: msg_b1
		{utcDay(2026, 11, 22), perMsg(2)}, // session 3333: msg_c1, msg_c2
		{utcDay(2026, 11, 23), Totals{}},
	}
	for _, c := range cases {
		if got := mustDay(t, s, c.day); got != c.want {
			t.Errorf("Day(%s) = %+v, want %+v", c.day.Format(time.DateOnly), got, c.want)
		}
	}
}

func TestDayBoundaryAndTimeZone(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "-home-u-globex", "a.jsonl"),
		line("msg_1", "2026-11-20T02:30:00Z", 1),
		// A message without a timestamp belongs to no day.
		line("msg_2", "", 1),
	)
	s := NewScanner(root)
	minus3 := time.FixedZone("UTC-3", -3*60*60)

	cases := []struct {
		name string
		day  time.Time
		want Totals
	}{
		{"20th in UTC", time.Date(2026, 11, 20, 23, 59, 0, 0, time.UTC), perMsg(1)},
		{"19th in UTC", time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), Totals{}},
		// 02:30Z is 23:30 of the previous day at UTC-3.
		{"19th in UTC-3", time.Date(2026, 11, 19, 8, 0, 0, 0, minus3), perMsg(1)},
		{"20th in UTC-3", time.Date(2026, 11, 20, 8, 0, 0, 0, minus3), Totals{}},
	}
	for _, c := range cases {
		if got := mustDay(t, s, c.day); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestDayDeduplicatesAcrossFiles(t *testing.T) {
	root := t.TempDir()
	// A resumed or forked session copies the earlier lines into a new file.
	write(t, filepath.Join(root, "-home-u-globex", "a.jsonl"),
		line("msg_1", "2026-11-20T10:00:00Z", 1),
		line("msg_2", "2026-11-20T10:01:00Z", 1),
	)
	write(t, filepath.Join(root, "-home-u-globex", "b.jsonl"),
		line("msg_1", "2026-11-20T10:00:00Z", 1),
		line("msg_3", "2026-11-20T10:02:00Z", 1),
	)
	s := NewScanner(root)
	if got := mustDay(t, s, utcDay(2026, 11, 20)); got != perMsg(3) {
		t.Errorf("Day = %+v, want %+v", got, perMsg(3))
	}
}

func TestDayFindsNestedSubagentTranscripts(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "-home-u-globex", "44444444-4444-4444-8444-444444444444", "subagents", "x.jsonl"),
		line("msg_sub", "2026-11-20T10:00:00Z", 1),
	)
	// Only *.jsonl files are transcripts.
	write(t, filepath.Join(root, "-home-u-globex", "notes.txt"), line("msg_txt", "2026-11-20T10:00:00Z", 1))
	s := NewScanner(root)
	if got := mustDay(t, s, utcDay(2026, 11, 20)); got != perMsg(1) {
		t.Errorf("Day = %+v, want %+v", got, perMsg(1))
	}
}

func TestDayCache(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "-home-u-globex", "a.jsonl")
	b := filepath.Join(root, "-home-u-initech", "b.jsonl")
	write(t, a, line("msg_a1", "2026-11-20T10:00:00Z", 1))
	write(t, b, line("msg_b1", "2026-11-20T11:00:00Z", 1))

	s := NewScanner(root)
	reads := countReads(s)
	day := utcDay(2026, 11, 20)

	if got := mustDay(t, s, day); got != perMsg(2) {
		t.Fatalf("first Day = %+v, want %+v", got, perMsg(2))
	}
	if reads[a] != 1 || reads[b] != 1 {
		t.Fatalf("first Day reads = %v, want one per file", reads)
	}

	// Nothing changed: nothing is read again.
	if got := mustDay(t, s, day); got != perMsg(2) {
		t.Errorf("second Day = %+v, want %+v", got, perMsg(2))
	}
	if reads[a] != 1 || reads[b] != 1 {
		t.Errorf("unchanged files were re-read: %v", reads)
	}

	// A new message in a: only a is read again, and it is included.
	appendTo(t, a, line("msg_a2", "2026-11-20T12:00:00Z", 1))
	if got := mustDay(t, s, day); got != perMsg(3) {
		t.Errorf("after append Day = %+v, want %+v", got, perMsg(3))
	}
	if reads[a] != 2 || reads[b] != 1 {
		t.Errorf("after append reads = %v, want a twice and b once", reads)
	}

	// A cached file stays usable for a day its mtime would otherwise rule
	// out, and asking for that day does not evict it.
	if got := mustDay(t, s, utcDay(2100, 1, 1)); got != (Totals{}) {
		t.Errorf("far future Day = %+v, want zero", got)
	}
	if got := mustDay(t, s, day); got != perMsg(3) {
		t.Errorf("Day after another day = %+v, want %+v", got, perMsg(3))
	}
	if reads[a] != 2 || reads[b] != 1 {
		t.Errorf("asking for another day caused re-reads: %v", reads)
	}

	// A deleted file takes its tokens with it and leaves the cache.
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if got := mustDay(t, s, day); got != perMsg(2) {
		t.Errorf("after delete Day = %+v, want %+v", got, perMsg(2))
	}
	if _, ok := s.files[b]; ok {
		t.Error("deleted file is still cached")
	}
	if len(s.files) != 1 {
		t.Errorf("cache holds %d files, want 1", len(s.files))
	}
}

func TestDayRereadsOnModTimeChange(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "-home-u-globex", "a.jsonl")
	write(t, a, line("msg_1", "2026-11-20T10:00:00Z", 1))
	s := NewScanner(root)
	reads := countReads(s)
	day := utcDay(2026, 11, 20)
	mustDay(t, s, day)

	// Same size, different content and mtime: the mtime alone must trigger
	// the re-read.
	write(t, a, line("msg_2", "2026-11-20T10:00:00Z", 2))
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(a, later, later); err != nil {
		t.Fatal(err)
	}
	if got := mustDay(t, s, day); got != (Totals{Input: 2400, Output: 600, CacheRead: 16000, CacheCreation: 1000, Messages: 1}) {
		t.Errorf("Day = %+v, want the rewritten message", got)
	}
	if reads[a] != 2 {
		t.Errorf("reads = %d, want 2", reads[a])
	}
}

func TestDaySkipsFilesOlderThanTheDay(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "-home-u-globex", "old.jsonl")
	fresh := filepath.Join(root, "-home-u-globex", "fresh.jsonl")
	// The content claims the 20th, but a file last written on the 19th
	// cannot really hold it: proving the skip needs a file that would
	// otherwise count.
	write(t, old, line("msg_old", "2026-11-20T10:00:00Z", 1))
	write(t, fresh, line("msg_new", "2026-11-20T10:00:00Z", 1))
	before := time.Date(2026, 11, 19, 23, 59, 59, 0, time.UTC)
	if err := os.Chtimes(old, before, before); err != nil {
		t.Fatal(err)
	}
	within := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(fresh, within, within); err != nil {
		t.Fatal(err)
	}

	s := NewScanner(root)
	reads := countReads(s)
	if got := mustDay(t, s, utcDay(2026, 11, 20)); got != perMsg(1) {
		t.Errorf("Day = %+v, want %+v", got, perMsg(1))
	}
	if reads[old] != 0 {
		t.Errorf("old file was opened %d times, want 0", reads[old])
	}
	if reads[fresh] != 1 {
		t.Errorf("fresh file was read %d times, want 1", reads[fresh])
	}
	if _, ok := s.files[old]; ok {
		t.Error("skipped file must not be cached")
	}
}

func TestDayMissingRoot(t *testing.T) {
	s := NewScanner(filepath.Join(t.TempDir(), "nope"))
	got, err := s.Day(utcDay(2026, 11, 20))
	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if got != (Totals{}) {
		t.Errorf("Day = %+v, want zero", got)
	}
}

func TestDayIgnoresMalformedLines(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "-home-u-globex", "a.jsonl"),
		"{broken\n",
		line("msg_1", "2026-11-20T10:00:00Z", 1),
		"\n",
		"not json at all\n",
		`{"type":"assistant","timestamp":"not a time","message":{"id":"msg_bad_ts","model":"claude-fable-5-2","usage":{"input_tokens":5}}}`+"\n",
		line("msg_2", "2026-11-20T10:00:01Z", 1),
	)
	s := NewScanner(root)
	if got := mustDay(t, s, utcDay(2026, 11, 20)); got != perMsg(2) {
		t.Errorf("Day = %+v, want %+v", got, perMsg(2))
	}
}

func TestDaySkipsUnreadable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("permissions do not restrict root")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "-home-u-globex", "locked.jsonl")
	lockedDir := filepath.Join(root, "-home-u-initech")
	write(t, locked, line("msg_locked", "2026-11-20T10:00:00Z", 1))
	write(t, filepath.Join(lockedDir, "in.jsonl"), line("msg_in", "2026-11-20T10:00:00Z", 1))
	write(t, filepath.Join(root, "-home-u-globex", "ok.jsonl"), line("msg_ok", "2026-11-20T10:00:00Z", 1))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockedDir, 0); err != nil {
		t.Fatal(err)
	}
	// TempDir cleanup needs to enter the directory again.
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })

	s := NewScanner(root)
	got, err := s.Day(utcDay(2026, 11, 20))
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if got != perMsg(1) {
		t.Errorf("Day = %+v, want %+v", got, perMsg(1))
	}
}

func TestDayConcurrent(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 8; i++ {
		write(t, filepath.Join(root, "-home-u-globex", fmt.Sprintf("f%d.jsonl", i)),
			line(fmt.Sprintf("msg_%d", i), "2026-11-20T10:00:00Z", 1),
			line(fmt.Sprintf("msg_next_%d", i), "2026-11-21T10:00:00Z", 1),
		)
	}
	s := NewScanner(root)

	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				day := utcDay(2026, 11, 20+(g+i)%2)
				got, err := s.Day(day)
				if err != nil || got != perMsg(8) {
					select {
					case errs <- fmt.Sprintf("Day(%s) = %+v, %v", day.Format(time.DateOnly), got, err):
					default:
					}
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
