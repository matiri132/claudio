// Package transcript reads Claude Code session transcripts (JSONL) into a
// small, tolerant model shared by every feature that needs more than the
// per-session summary: artifacts, the conversation viewer, daily usage,
// titles and handoffs.
//
// The JSONL format is internal to Claude Code and not a stable API. This
// package is the only place that knows its shape: unknown entry types and
// unknown fields are ignored, and a malformed line is skipped instead of
// failing the whole file.
package transcript

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"time"
)

// Entry types this package gives a name to. Any other value is passed
// through untouched in Entry.Type.
const (
	TypeUser        = "user"
	TypeAssistant   = "assistant"
	TypeSystem      = "system"
	TypeAITitle     = "ai-title"
	TypeCustomTitle = "custom-title"
	TypeAgentName   = "agent-name"
)

// Block kinds inside a message.
const (
	BlockText       = "text"
	BlockThinking   = "thinking"
	BlockToolUse    = "tool_use"
	BlockToolResult = "tool_result"
)

// Entry is one line of a transcript.
type Entry struct {
	Type        string
	Subtype     string // system entries: "turn_duration", "local_command", ...
	SessionID   string
	Timestamp   time.Time // zero when the line carries none
	Cwd         string
	IsSidechain bool
	// IsMeta marks entries Claude Code wrote on the user's behalf that the
	// user never typed: caveats around local commands, injected context.
	IsMeta bool
	// GitBranch is the branch checked out in the session folder when the
	// line was written, when it is a git repository.
	GitBranch string

	AITitle     string // Type == "ai-title"
	CustomTitle string // Type == "custom-title" (written by /rename)
	AgentName   string // Type == "agent-name"

	Content string   // system entries with textual content
	Message *Message // user / assistant entries
}

// Message is the API-shaped message of a user or assistant entry.
type Message struct {
	ID     string
	Role   string
	Model  string
	Usage  Usage
	Blocks []Block // string content is normalized to a single text block
}

// Usage is the token accounting of one assistant message. Claude Code
// writes one line per content block and repeats the usage on each, so
// totals must be deduplicated by Message.ID.
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

// Total is the sum of every token class.
func (u Usage) Total() int {
	return u.InputTokens + u.OutputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
}

// Block is one content block of a message.
type Block struct {
	Type string

	Text     string // text
	Thinking string // thinking

	ID    string          // tool_use: id
	Name  string          // tool_use: tool name
	Input json.RawMessage // tool_use: arguments, tool-specific

	ToolUseID string // tool_result: the tool_use it answers
	Result    string // tool_result: content flattened to text
	IsError   bool   // tool_result
}

// InputString returns the string value of a top-level key of a tool_use
// input, or "" when absent or not a string.
func (b Block) InputString(key string) string {
	if len(b.Input) == 0 {
		return ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b.Input, &m) != nil {
		return ""
	}
	var s string
	if json.Unmarshal(m[key], &s) != nil {
		return ""
	}
	return s
}

// ErrStop can be returned by a Scan callback to end the scan early without
// reporting an error.
var ErrStop = errors.New("transcript: stop")

type rawEntry struct {
	Type        string          `json:"type"`
	Subtype     string          `json:"subtype"`
	SessionID   string          `json:"sessionId"`
	Timestamp   string          `json:"timestamp"`
	Cwd         string          `json:"cwd"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	GitBranch   string          `json:"gitBranch"`
	AITitle     string          `json:"aiTitle"`
	CustomTitle string          `json:"customTitle"`
	AgentName   string          `json:"agentName"`
	Content     json.RawMessage `json:"content"`
	Message     json.RawMessage `json:"message"`
}

type rawMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Usage   Usage           `json:"usage"`
	Content json.RawMessage `json:"content"`
}

type rawBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

// Scan calls fn for every well-formed line of the transcript at path, in
// file order. Malformed lines are skipped. Returning ErrStop from fn ends
// the scan with a nil error; any other error is returned as is.
func Scan(path string, fn func(Entry) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	// Lines can be large: a single tool result may embed a whole file.
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		e, ok := Parse(sc.Bytes())
		if !ok {
			continue
		}
		if err := fn(e); err != nil {
			if errors.Is(err, ErrStop) {
				return nil
			}
			return err
		}
	}
	return sc.Err()
}

// Parse decodes a single transcript line. ok is false for malformed JSON.
func Parse(line []byte) (Entry, bool) {
	var r rawEntry
	if err := json.Unmarshal(line, &r); err != nil {
		return Entry{}, false
	}
	e := Entry{
		Type:        r.Type,
		Subtype:     r.Subtype,
		SessionID:   r.SessionID,
		Cwd:         r.Cwd,
		IsSidechain: r.IsSidechain,
		IsMeta:      r.IsMeta,
		GitBranch:   r.GitBranch,
		AITitle:     r.AITitle,
		CustomTitle: r.CustomTitle,
		AgentName:   r.AgentName,
	}
	if r.Timestamp != "" {
		if t, err := time.Parse(time.RFC3339Nano, r.Timestamp); err == nil {
			e.Timestamp = t
		}
	}
	if len(r.Content) > 0 {
		var s string
		if json.Unmarshal(r.Content, &s) == nil {
			e.Content = s
		}
	}
	if len(r.Message) > 0 {
		var m rawMessage
		if json.Unmarshal(r.Message, &m) == nil {
			e.Message = &Message{
				ID:     m.ID,
				Role:   m.Role,
				Model:  m.Model,
				Usage:  m.Usage,
				Blocks: parseBlocks(m.Content),
			}
		}
	}
	return e, true
}

func parseBlocks(raw json.RawMessage) []Block {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []Block{{Type: BlockText, Text: s}}
	}
	var rbs []rawBlock
	if json.Unmarshal(raw, &rbs) != nil {
		return nil
	}
	out := make([]Block, 0, len(rbs))
	for _, rb := range rbs {
		b := Block{
			Type:      rb.Type,
			Text:      rb.Text,
			Thinking:  rb.Thinking,
			ID:        rb.ID,
			Name:      rb.Name,
			Input:     rb.Input,
			ToolUseID: rb.ToolUseID,
			IsError:   rb.IsError,
		}
		if rb.Type == BlockToolResult {
			b.Result = flattenResult(rb.Content)
		}
		out = append(out, b)
	}
	return out
}

// flattenResult turns a tool_result content (a string, or an array of
// {type:"text", text:...} blocks) into plain text. Non-text blocks, such
// as images, are dropped.
func flattenResult(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []rawBlock
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	out := ""
	for _, p := range parts {
		if p.Type != BlockText {
			continue
		}
		if out != "" {
			out += "\n"
		}
		out += p.Text
	}
	return out
}
