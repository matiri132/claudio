package transcript

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

func fixture(bucket, id string) string {
	return filepath.Join(testkit.FixturesRoot(), bucket, id+".jsonl")
}

const richSession = "11111111-1111-4111-8111-111111111111"

func TestScanRichFixture(t *testing.T) {
	var (
		entries, toolUses, toolErrors, thinking int
		customTitle, aiTitle                    string
		usageByMsg                              = map[string]Usage{}
		tools                                   []string
	)
	err := Scan(fixture("-home-u-acme-api", richSession), func(e Entry) error {
		entries++
		if e.CustomTitle != "" {
			customTitle = e.CustomTitle
		}
		if e.AITitle != "" {
			aiTitle = e.AITitle
		}
		if e.Message == nil {
			return nil
		}
		if e.Type == TypeAssistant && e.Message.ID != "" {
			usageByMsg[e.Message.ID] = e.Message.Usage
		}
		for _, b := range e.Message.Blocks {
			switch b.Type {
			case BlockToolUse:
				toolUses++
				tools = append(tools, b.Name)
			case BlockToolResult:
				if b.IsError {
					toolErrors++
				}
			case BlockThinking:
				thinking++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// 23 lines in the file, one of them malformed on purpose.
	if entries != 22 {
		t.Errorf("entries = %d, want 22 (malformed line must be skipped)", entries)
	}
	if toolUses != 5 || toolErrors != 1 || thinking != 1 {
		t.Errorf("toolUses=%d toolErrors=%d thinking=%d, want 5/1/1", toolUses, toolErrors, thinking)
	}
	if customTitle != "ACME-118 ACME-121 nightly ETL retries" || aiTitle != "Add retries to nightly ETL" {
		t.Errorf("titles: custom=%q ai=%q", customTitle, aiTitle)
	}
	// msg_a1 is written on two lines; deduplicated it is one message.
	if len(usageByMsg) != 8 {
		t.Errorf("distinct assistant messages = %d, want 8", len(usageByMsg))
	}
	if got := usageByMsg["msg_a1"].Total(); got != 10000 {
		t.Errorf("msg_a1 total = %d, want 10000", got)
	}
	want := []string{"Write", "Edit", "Write", "Bash", "MultiEdit"}
	for i, n := range want {
		if i >= len(tools) || tools[i] != n {
			t.Fatalf("tools = %v, want %v", tools, want)
		}
	}
}

func TestBlockAccessors(t *testing.T) {
	var path, result string
	_ = Scan(fixture("-home-u-acme-api", richSession), func(e Entry) error {
		if e.Message == nil {
			return nil
		}
		for _, b := range e.Message.Blocks {
			if b.Type == BlockToolUse && b.ID == "tu_1" {
				path = b.InputString("file_path")
			}
			if b.Type == BlockToolResult && b.ToolUseID == "tu_4" {
				result = b.Result
			}
		}
		return nil
	})
	if path != "/home/u/acme-api/etl/retry.py" {
		t.Errorf("InputString(file_path) = %q", path)
	}
	if result != "4 passed in 0.31s" {
		t.Errorf("tool result = %q", result)
	}
}

func TestStringContentBecomesTextBlock(t *testing.T) {
	e, ok := Parse([]byte(`{"type":"user","message":{"role":"user","content":"hello"}}`))
	if !ok || e.Message == nil || len(e.Message.Blocks) != 1 || e.Message.Blocks[0].Text != "hello" {
		t.Fatalf("string content not normalized: %+v", e.Message)
	}
}

func TestResultArrayIsFlattened(t *testing.T) {
	e, _ := Parse([]byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":[{"type":"text","text":"a"},{"type":"image","source":{}},{"type":"text","text":"b"}]}]}}`))
	if got := e.Message.Blocks[0].Result; got != "a\nb" {
		t.Errorf("flattened result = %q, want %q", got, "a\nb")
	}
}

func TestScanStopsEarly(t *testing.T) {
	n := 0
	err := Scan(fixture("-home-u-acme-api", richSession), func(Entry) error {
		n++
		if n == 3 {
			return ErrStop
		}
		return nil
	})
	if err != nil || n != 3 {
		t.Errorf("ErrStop: err=%v n=%d, want nil/3", err, n)
	}
	boom := errors.New("boom")
	if err := Scan(fixture("-home-u-acme-api", richSession), func(Entry) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("callback error not propagated: %v", err)
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	if _, ok := Parse([]byte(`{"type":"assistant","sessionId":"broken`)); ok {
		t.Error("malformed line reported as ok")
	}
	// Unknown types and fields are not errors.
	if e, ok := Parse([]byte(`{"type":"brand-new-type","whatever":1}`)); !ok || e.Type != "brand-new-type" {
		t.Errorf("unknown type: ok=%v type=%q", ok, e.Type)
	}
}

func TestScanMissingFile(t *testing.T) {
	if err := Scan(filepath.Join(t.TempDir(), "nope.jsonl"), func(Entry) error { return nil }); err == nil {
		t.Error("missing file: want an error")
	}
}
