// Package conversation turns a session transcript into a read-only,
// plain-text model of what was said: who typed what, what Claude answered
// and which tools ran. It produces data and wrapped lines of text only; the
// terminal, colors and scrolling belong to whoever displays them.
package conversation

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/transcript"
)

// Kind classifies an Item.
type Kind int

const (
	KindUser      Kind = iota + 1 // something the person typed
	KindAssistant                 // Claude's text
	KindThinking                  // Claude's reasoning
	KindTool                      // one tool call with its result
	KindNotice                    // interruption, local command output, API error, turn duration
)

// Item is one entry of the conversation.
type Item struct {
	Kind Kind
	Time time.Time
	Text string    // user / assistant / thinking / notice text
	Tool *ToolCall // only for KindTool
}

// ToolCall is a tool invocation paired with its result.
type ToolCall struct {
	Name    string // "Bash", "Write", ...
	Summary string // one line saying what the call was about; "" when unknown
	Result  string // flattened result text ("" while pending)
	IsError bool
	Pending bool // no tool_result found in the transcript
}

const (
	// Claude Code writes API errors and compaction notes as assistant
	// messages of this pseudo model.
	syntheticModel = "<synthetic>"

	interruptedPrefix = "[Request interrupted by user"
	interruptedText   = "Interrupted by user"

	subtypeLocalCommand = "local_command"
)

// Load reads the transcript at path into items, in file order.
func Load(path string) ([]Item, error) {
	var items []Item
	// Index of the item waiting for each tool_use id. Results arrive in a
	// later user entry, possibly out of order when tools run in parallel.
	waiting := map[string]int{}

	err := transcript.Scan(path, func(e transcript.Entry) error {
		// Sidechain lines are subagent traffic, not this conversation.
		if e.IsSidechain {
			return nil
		}
		switch e.Type {
		case transcript.TypeUser:
			if e.Message == nil {
				return nil
			}
			for _, b := range e.Message.Blocks {
				switch b.Type {
				case transcript.BlockText:
					text := strings.TrimSpace(b.Text)
					if text == "" {
						continue
					}
					// Text Claude Code wrote in the user's name: meta
					// entries and the XML wrappers around slash commands.
					// A command is worth one line; the rest is plumbing.
					if name, ok := slashCommand(text); ok {
						items = append(items, Item{Kind: KindNotice, Time: e.Timestamp, Text: "ran " + name})
						continue
					}
					// A shell command the user ran with the ! prefix.
					if cmd, ok := between(text, "<bash-input>", "</bash-input>"); ok {
						items = append(items, Item{Kind: KindNotice, Time: e.Timestamp, Text: "ran ! " + oneLine(cmd)})
						continue
					}
					if e.IsMeta || isPlumbing(text) {
						continue
					}
					if strings.HasPrefix(text, interruptedPrefix) {
						items = append(items, Item{Kind: KindNotice, Time: e.Timestamp, Text: interruptedText})
						continue
					}
					items = append(items, Item{Kind: KindUser, Time: e.Timestamp, Text: collapsePasted(text)})
				case transcript.BlockToolResult:
					i, ok := waiting[b.ToolUseID]
					if !ok {
						continue
					}
					delete(waiting, b.ToolUseID)
					t := items[i].Tool
					t.Result, t.IsError, t.Pending = b.Result, b.IsError, false
				}
			}
		case transcript.TypeAssistant:
			if e.Message == nil {
				return nil
			}
			textKind := KindAssistant
			if e.Message.Model == syntheticModel {
				textKind = KindNotice
			}
			for _, b := range e.Message.Blocks {
				switch b.Type {
				case transcript.BlockText:
					if text := strings.TrimSpace(b.Text); text != "" {
						items = append(items, Item{Kind: textKind, Time: e.Timestamp, Text: text})
					}
				case transcript.BlockThinking:
					if text := strings.TrimSpace(b.Thinking); text != "" {
						items = append(items, Item{Kind: KindThinking, Time: e.Timestamp, Text: text})
					}
				case transcript.BlockToolUse:
					items = append(items, Item{Kind: KindTool, Time: e.Timestamp, Tool: &ToolCall{
						Name:    b.Name,
						Summary: toolSummary(b),
						Pending: true,
					}})
					if b.ID != "" {
						waiting[b.ID] = len(items) - 1
					}
				}
			}
		case transcript.TypeSystem:
			if e.Subtype != subtypeLocalCommand {
				return nil
			}
			if text := strings.TrimSpace(e.Content); text != "" {
				items = append(items, Item{Kind: KindNotice, Time: e.Timestamp, Text: text})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// Tools whose most telling argument is the file they act on.
var pathTools = map[string]bool{
	"Write": true, "Edit": true, "MultiEdit": true, "Read": true, "NotebookEdit": true,
}

var summaryFallbackKeys = []string{"description", "query", "pattern", "url", "prompt"}

func toolSummary(b transcript.Block) string {
	var s string
	switch {
	case b.Name == "Bash":
		s = b.InputString("command")
	case pathTools[b.Name]:
		s = b.InputString("file_path")
		if s == "" && b.Name == "NotebookEdit" {
			s = b.InputString("notebook_path")
		}
	}
	if s = oneLine(s); s != "" {
		return s
	}
	for _, k := range summaryFallbackKeys {
		if s = oneLine(b.InputString(k)); s != "" {
			return s
		}
	}
	return ""
}

// oneLine keeps the first non-blank line of s and marks the cut with an
// ellipsis, so a heredoc or a long prompt stays a one-line summary without
// pretending to be the whole thing.
// slashCommand recognises the wrapper Claude Code writes when the user
// runs a slash command: <command-name>/model</command-name>...
func slashCommand(text string) (string, bool) {
	const open, closeTag = "<command-name>", "</command-name>"
	i := strings.Index(text, open)
	if i < 0 || !strings.HasPrefix(text, "<command-") {
		return "", false
	}
	rest := text[i+len(open):]
	j := strings.Index(rest, closeTag)
	if j < 0 {
		return "", false
	}
	name := strings.TrimSpace(rest[:j])
	if name == "" {
		return "", false
	}
	return name, true
}

// between returns what text holds between a leading open tag and its
// closing tag.
func between(text, open, closeTag string) (string, bool) {
	if !strings.HasPrefix(text, open) {
		return "", false
	}
	rest := text[len(open):]
	j := strings.Index(rest, closeTag)
	if j < 0 {
		return "", false
	}
	return strings.TrimSpace(rest[:j]), true
}

// isPlumbing reports whether a user text is entirely a block Claude Code
// generated: local command output and caveats, system reminders.
func isPlumbing(text string) bool {
	for _, p := range []string{
		"<local-command-", "<system-reminder>", "<command-message>", "<command-args>",
		"<bash-stdout>", "<bash-stderr>", "<task-notification>", "<artifact-content-",
	} {
		if strings.HasPrefix(text, p) {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	first, more := "", false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if first != "" {
			more = true
			break
		}
		first = l
	}
	if more {
		first += " …"
	}
	return first
}

var pastedRe = regexp.MustCompile(`(?s)<pasted_content\b[^>]*>(.*?)</pasted_content>`)

// collapsePasted replaces pasted blocks by a one-line placeholder: a paste
// can be thousands of lines and would bury what the person actually typed.
func collapsePasted(text string) string {
	if !strings.Contains(text, "<pasted_content") {
		return text
	}
	return pastedRe.ReplaceAllStringFunc(text, func(m string) string {
		body := strings.Trim(pastedRe.FindStringSubmatch(m)[1], "\r\n")
		n := 0
		if body != "" {
			n = strings.Count(body, "\n") + 1
		}
		return "[pasted text, " + strconv.Itoa(n) + " lines]"
	})
}

// Search returns the indexes into lines whose text contains query,
// case-insensitively, skipping KindTool lines (tool commands and results are
// noise when searching a conversation). An empty or all-space query returns
// nil.
func Search(lines []Line, query string) []int {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	q := strings.ToLower(query)
	var hits []int
	for i, l := range lines {
		if l.Kind == KindTool {
			continue
		}
		if strings.Contains(strings.ToLower(l.Text), q) {
			hits = append(hits, i)
		}
	}
	return hits
}
