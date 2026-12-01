package conversation

import (
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/testkit"
)

// checkLines asserts the invariants every rendered line must hold.
func checkLines(t *testing.T, lines []Line, items []Item, width int) {
	t.Helper()
	seenHead := map[int]bool{}
	for n, l := range lines {
		if w := cells(l.Text); w > width {
			t.Errorf("width %d: line %d is %d cells: %q", width, n, w, l.Text)
		}
		if strings.TrimRight(l.Text, " ") != l.Text {
			t.Errorf("width %d: line %d has trailing spaces: %q", width, n, l.Text)
		}
		if strings.ContainsAny(l.Text, "\x1b\n\r\t") {
			t.Errorf("width %d: line %d has control characters: %q", width, n, l.Text)
		}
		if l.Item < 0 || l.Item >= len(items) {
			t.Fatalf("line %d: item index %d out of range", n, l.Item)
		}
		if l.Kind != items[l.Item].Kind {
			t.Errorf("line %d: kind %d, item kind %d", n, l.Kind, items[l.Item].Kind)
		}
		if n > 0 && l.Item < lines[n-1].Item {
			t.Errorf("line %d: items out of order", n)
		}
		if l.Head {
			if seenHead[l.Item] {
				t.Errorf("item %d has two head lines", l.Item)
			}
			seenHead[l.Item] = true
			if n > 0 && lines[n-1].Item == l.Item {
				t.Errorf("item %d: head is not its first line", l.Item)
			}
		}
	}
	if len(seenHead) != len(items) {
		t.Errorf("width %d: %d head lines for %d items", width, len(seenHead), len(items))
	}
	if len(lines) > 0 && lines[len(lines)-1].Text == "" {
		t.Errorf("width %d: trailing separator after the last item", width)
	}
}

func TestRenderGolden(t *testing.T) {
	items := mustLoad(t, richFixture())
	lines := Render(items, RenderOptions{Width: 80})
	checkLines(t, lines, items, 80)
	testkit.Golden(t, "render_80.golden.txt", []byte(strings.Join(texts(lines), "\n")+"\n"))
}

func TestRenderNeverExceedsWidth(t *testing.T) {
	items := mustLoad(t, richFixture())
	// Stress the fixture with content it lacks: wide runes, long words,
	// indentation, tabs and escapes.
	items = append(items,
		Item{Kind: KindUser, Text: "日本語のテキストを折り返す テスト 🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀🚀 fin"},
		Item{Kind: KindAssistant, Text: "see https://example.invalid/" + strings.Repeat("segment/", 30) + "\n\n\tindented\twith tabs\r\n" + strings.Repeat(" ", 60) + "deep"},
		Item{Kind: KindTool, Tool: &ToolCall{Name: "Bash", Summary: strings.Repeat("x", 300), Result: "\x1b[31mred\x1b[0m\n" + strings.Repeat("0123456789", 40), IsError: true}},
		Item{Kind: KindThinking, Text: strings.Repeat("思考", 100)},
	)
	for _, width := range []int{20, 40, 80, 120} {
		for _, show := range []bool{false, true} {
			lines := Render(items, RenderOptions{Width: width, ShowThinking: show})
			checkLines(t, lines, items, width)
		}
	}
}

func TestRenderMinimumWidth(t *testing.T) {
	items := []Item{{Kind: KindUser, Text: "one two three four five six seven"}}
	if got, want := Render(items, RenderOptions{Width: 3}), Render(items, RenderOptions{Width: 20}); !reflect.DeepEqual(got, want) {
		t.Errorf("width 3 = %q, want the width 20 layout %q", texts(got), texts(want))
	}
}

func TestRenderWrapping(t *testing.T) {
	tests := []struct {
		name string
		item Item
		want []string
	}{
		{
			name: "word boundaries and continuation indent",
			item: Item{Kind: KindUser, Text: "alpha beta gamma delta epsilon zeta"},
			want: []string{"> alpha beta gamma", "  delta epsilon zeta"},
		},
		{
			name: "long word is hard-split",
			item: Item{Kind: KindAssistant, Text: "go " + strings.Repeat("a", 40)},
			want: []string{"● go", "  " + strings.Repeat("a", 18), "  " + strings.Repeat("a", 18), "  aaaa"},
		},
		{
			name: "newlines kept, tabs expanded, carriage returns dropped",
			item: Item{Kind: KindNotice, Text: "first\r\n\n\tsecond"},
			want: []string{"! first", "", "      second"},
		},
		{
			name: "CJK runes take two cells",
			item: Item{Kind: KindUser, Text: strings.Repeat("語", 12)},
			want: []string{"> " + strings.Repeat("語", 9), "  " + strings.Repeat("語", 3)},
		},
		{
			name: "emoji take two cells",
			item: Item{Kind: KindUser, Text: "ship it 🚀🚀🚀🚀🚀 now"},
			want: []string{"> ship it 🚀🚀🚀🚀🚀", "  now"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines := Render([]Item{tt.item}, RenderOptions{Width: 20})
			checkLines(t, lines, []Item{tt.item}, 20)
			if got := texts(lines); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestRenderThinking(t *testing.T) {
	items := []Item{
		{Kind: KindThinking, Text: "step one\nstep two\nstep three"},
		{Kind: KindAssistant, Text: "Done."},
	}
	collapsed := texts(Render(items, RenderOptions{Width: 40}))
	if want := []string{"· thinking (3 lines)", "", "● Done."}; !reflect.DeepEqual(collapsed, want) {
		t.Errorf("collapsed = %q, want %q", collapsed, want)
	}
	shown := texts(Render(items, RenderOptions{Width: 40, ShowThinking: true}))
	if want := []string{"· step one", "  step two", "  step three", "", "● Done."}; !reflect.DeepEqual(shown, want) {
		t.Errorf("shown = %q, want %q", shown, want)
	}
}

func TestRenderToolResult(t *testing.T) {
	tool := func(result string) []Item {
		return []Item{{Kind: KindTool, Tool: &ToolCall{Name: "Bash", Summary: "ls", Result: result}}}
	}
	eight := "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\n"

	got := texts(Render(tool(eight), RenderOptions{Width: 40}))
	want := []string{"⚙ Bash  ls", "    l1", "    l2", "    l3", "    l4", "    l5", "    … (+3 more lines)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("default cap:\ngot  %q\nwant %q", got, want)
	}

	got = texts(Render(tool(eight), RenderOptions{Width: 40, MaxResultLines: 2}))
	want = []string{"⚙ Bash  ls", "    l1", "    l2", "    … (+6 more lines)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cap 2:\ngot  %q\nwant %q", got, want)
	}

	// Exactly at the cap: nothing is hidden, so no ellipsis line.
	got = texts(Render(tool("l1\nl2"), RenderOptions{Width: 40, MaxResultLines: 2}))
	want = []string{"⚙ Bash  ls", "    l1", "    l2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("at cap:\ngot  %q\nwant %q", got, want)
	}

	got = texts(Render([]Item{
		{Kind: KindTool, Tool: &ToolCall{Name: "TodoWrite", Result: "  \n"}},
		{Kind: KindTool, Tool: &ToolCall{Name: "Write", Summary: "/etc/acme/x.conf", Result: "EACCES", IsError: true}},
	}, RenderOptions{Width: 40}))
	want = []string{"⚙ TodoWrite", "", "⚙ Write  /etc/acme/x.conf (error)", "    EACCES"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("heads:\ngot  %q\nwant %q", got, want)
	}
}
