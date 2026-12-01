package conversation

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/mattn/go-runewidth"
)

// Line is one screen line of the rendered conversation.
type Line struct {
	Text string // one screen line, already wrapped to the requested width, no trailing spaces, no ANSI
	Item int    // index into the items slice this line belongs to
	Kind Kind
	Head bool // true for the first line of an item (the one carrying its marker)
}

// RenderOptions controls Render.
type RenderOptions struct {
	Width          int  // total width in terminal cells; values < 20 are treated as 20
	MaxResultLines int  // lines of tool result shown per tool call; 0 means 5; the rest is replaced by one line "… (+N more lines)"
	ShowThinking   bool // false: thinking items are rendered as the single line "· thinking (N lines)"
}

const (
	minWidth          = 20
	defaultMaxResults = 5
	resultIndent      = "    "
	tabSpaces         = "    "
)

var markers = map[Kind]string{
	KindUser:      "> ",
	KindAssistant: "● ",
	KindThinking:  "· ",
	KindTool:      "⚙ ",
	KindNotice:    "! ",
}

// The markers are East Asian "ambiguous width" runes. Measuring with a
// fixed condition instead of the process locale keeps the layout (and the
// golden files) identical on every machine.
var widthCond = func() *runewidth.Condition {
	c := runewidth.NewCondition()
	c.EastAsianWidth = false
	c.StrictEmojiNeutral = true
	return c
}()

func cells(s string) int { return widthCond.StringWidth(s) }

// Render turns items into wrapped lines.
func Render(items []Item, o RenderOptions) []Line {
	width := o.Width
	if width < minWidth {
		width = minWidth
	}
	maxResults := o.MaxResultLines
	if maxResults <= 0 {
		maxResults = defaultMaxResults
	}

	var lines []Line
	for i, it := range items {
		add := func(text string) {
			lines = append(lines, Line{Text: text, Item: i, Kind: it.Kind})
		}
		start := len(lines)

		marker := markers[it.Kind]
		pad := strings.Repeat(" ", cells(marker))
		block := func(text string) {
			for n, l := range wrap(text, width-cells(marker)) {
				if n == 0 {
					add(strings.TrimRight(marker+l, " "))
				} else if l == "" {
					add("")
				} else {
					add(pad + l)
				}
			}
		}

		switch {
		case it.Kind == KindTool && it.Tool != nil:
			block(toolHead(*it.Tool))
			result := wrap(strings.TrimSpace(it.Tool.Result), width-len(resultIndent))
			if len(result) == 1 && result[0] == "" {
				result = nil
			}
			hidden := 0
			if len(result) > maxResults {
				hidden = len(result) - maxResults
				result = result[:maxResults]
			}
			for _, l := range result {
				if l == "" {
					add("")
				} else {
					add(resultIndent + l)
				}
			}
			if hidden > 0 {
				// With a big count the indented form can overflow the
				// narrowest widths; shed decoration before breaking the
				// width guarantee.
				n := strconv.Itoa(hidden)
				for _, more := range []string{
					resultIndent + "… (+" + n + " more lines)",
					"… (+" + n + " more lines)",
					"… (+" + n + ")",
				} {
					if cells(more) <= width {
						add(more)
						break
					}
				}
			}
		case it.Kind == KindThinking && !o.ShowThinking:
			n := strings.Count(strings.TrimSpace(it.Text), "\n") + 1
			add(marker + "thinking (" + strconv.Itoa(n) + " lines)")
		default:
			block(it.Text)
		}

		lines[start].Head = true
		if i < len(items)-1 {
			add("")
		}
	}
	return lines
}

func toolHead(t ToolCall) string {
	head := t.Name
	if t.Summary != "" {
		head += "  " + t.Summary
	}
	switch {
	case t.Pending:
		head += " (running)"
	case t.IsError:
		head += " (error)"
	}
	return head
}

// Tool output often carries color escapes; a plain-text model must not leak
// them into lines whose width is measured in cells.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)

func sanitize(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\t", tabSpaces)
	return strings.Map(func(r rune) rune {
		if r != '\n' && (r < 0x20 || r == 0x7f) {
			return -1
		}
		return r
	}, s)
}

// wrap breaks text into lines of at most avail cells. Existing newlines are
// kept as line breaks; an empty text yields one empty line.
func wrap(text string, avail int) []string {
	var out []string
	for _, l := range strings.Split(sanitize(text), "\n") {
		out = append(out, wrapLine(l, avail)...)
	}
	return out
}

func wrapLine(line string, avail int) []string {
	rest := strings.TrimLeft(line, " ")
	indent := len(line) - len(rest)
	// Keep code indentation, but never let it eat the room for the text.
	if indent > avail/2 {
		indent = avail / 2
	}

	var out []string
	cur := strings.Repeat(" ", indent)
	blank := true // cur holds no word yet
	for len(rest) > 0 {
		if rest[0] == ' ' {
			trimmed := strings.TrimLeft(rest, " ")
			spaces := rest[:len(rest)-len(trimmed)]
			rest = trimmed
			switch {
			case blank:
				// Spaces at a wrap point are not carried to the next line.
			case cells(cur)+len(spaces) <= avail:
				cur += spaces
			default:
				out = append(out, strings.TrimRight(cur, " "))
				cur, blank = "", true
			}
			continue
		}

		word := rest
		if i := strings.IndexByte(rest, ' '); i >= 0 {
			word = rest[:i]
		}
		rest = rest[len(word):]

		if cells(cur+word) <= avail {
			cur += word
			blank = false
			continue
		}
		if !blank {
			out = append(out, strings.TrimRight(cur, " "))
		}
		cur = ""
		blank = false
		if cells(word) <= avail {
			cur = word
			continue
		}
		// Hard split. The candidate is measured as a whole string because
		// combining marks and emoji sequences are not the sum of their runes.
		for _, r := range word {
			if cur != "" && cells(cur+string(r)) > avail {
				out = append(out, cur)
				cur = ""
			}
			cur += string(r)
		}
	}
	return append(out, strings.TrimRight(cur, " "))
}
