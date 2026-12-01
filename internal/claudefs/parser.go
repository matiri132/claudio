package claudefs

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/domain"
)

type rawEntry struct {
	Type        string          `json:"type"`
	SessionID   string          `json:"sessionId"`
	AITitle     string          `json:"aiTitle"`
	CustomTitle string          `json:"customTitle"`
	Timestamp   string          `json:"timestamp"`
	IsSidechain bool            `json:"isSidechain"`
	Cwd         string          `json:"cwd"`
	Message     json.RawMessage `json:"message"`
}

type rawMessage struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Usage   rawUsage        `json:"usage"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// typedPrompt reports whether a user entry is something the person typed.
// Claude Code also writes tool results and interruption markers as "user"
// entries; counting those made a session with two prompts and five tool
// calls look like eight turns.
func typedPrompt(content json.RawMessage) bool {
	if len(content) == 0 {
		return false
	}
	var text string
	if json.Unmarshal(content, &text) == nil {
		return !strings.HasPrefix(text, "[Request interrupted by user")
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return false
	}
	typed := false
	for _, b := range blocks {
		switch b.Type {
		case "tool_result":
			return false
		case "text":
			if !strings.HasPrefix(b.Text, "[Request interrupted by user") {
				typed = true
			}
		}
	}
	return typed
}

type rawUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
}

const syntheticModel = "<synthetic>"

// ParseSummary streams a JSONL transcript and produces a SessionSummary.
// Tolerant of unknown/extra fields and malformed lines.
func ParseSummary(path string) (domain.SessionSummary, error) {
	s := domain.SessionSummary{FilePath: path}

	fi, err := os.Stat(path)
	if err != nil {
		return s, err
	}
	s.SizeBytes = fi.Size()
	s.LastActivity = fi.ModTime()

	parentDir := filepath.Base(filepath.Dir(path))
	s.ProjectEncoded = parentDir
	s.ProjectDecoded = DecodeProjectDir(parentDir)

	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()

	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 0, 1<<20), 16<<20)

	var firstTS, lastTS time.Time
	var firstCwd string
	// Claude Code writes one line per content block of an assistant message
	// and repeats the message's usage on each. Tokens and the message count
	// are therefore taken once per message id, last line wins.
	usageByID := map[string]rawUsage{}
	seenAssistant := map[string]bool{}
	anon := 0
	for scan.Scan() {
		var e rawEntry
		if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
			continue
		}
		if e.SessionID != "" && s.ID == "" {
			s.ID = e.SessionID
		}
		if e.AITitle != "" {
			s.Title = e.AITitle
		}
		// /rename appends a custom-title line each time; the last one wins.
		if e.Type == "custom-title" {
			s.CustomTitle = e.CustomTitle
		}
		if e.Cwd != "" {
			if firstCwd == "" {
				firstCwd = e.Cwd
			}
			// Claude buckets a session by the cwd it was launched from,
			// encoding that path as the transcript's parent dir. A session
			// may `cd` elsewhere mid-run, recording other cwd values, but
			// `claude --resume <id>` only finds the session when invoked
			// from the launch cwd. So prefer the transcript cwd whose
			// encoding matches the bucket dir; fall back to first-seen.
			if s.Cwd == "" && EncodeProjectDir(e.Cwd) == parentDir {
				s.Cwd = e.Cwd
			}
		}
		if e.Timestamp != "" {
			if t, err := time.Parse(time.RFC3339Nano, e.Timestamp); err == nil {
				if firstTS.IsZero() || t.Before(firstTS) {
					firstTS = t
				}
				if t.After(lastTS) {
					lastTS = t
				}
			}
		}
		switch e.Type {
		case "user":
			if e.IsSidechain || len(e.Message) == 0 {
				break
			}
			var m rawMessage
			if err := json.Unmarshal(e.Message, &m); err == nil && typedPrompt(m.Content) {
				s.UserMsgs++
				s.Turns++
			}
		case "assistant":
			if len(e.Message) == 0 {
				break
			}
			var m rawMessage
			if err := json.Unmarshal(e.Message, &m); err != nil {
				break
			}
			// <synthetic> appears on auto-generated turns (errors,
			// compaction summaries): not a model, not a message Claude
			// wrote, and its usage is all zeros.
			if m.Model == syntheticModel {
				break
			}
			if m.Model != "" {
				s.Model = m.Model
			}
			anon++
			key := m.ID
			if key == "" {
				// No id to deduplicate by: count the line on its own.
				key = fmt.Sprintf("\x00line-%d", anon)
			}
			usageByID[key] = m.Usage
			if !e.IsSidechain && !seenAssistant[key] {
				seenAssistant[key] = true
				s.AssistantMsgs++
			}
		}
	}
	for _, u := range usageByID {
		s.InputTokens += u.InputTokens
		s.OutputTokens += u.OutputTokens
		s.CacheReadTokens += u.CacheReadInputTokens
		s.CacheCreationTokens += u.CacheCreationInputTokens
	}
	if !firstTS.IsZero() {
		s.StartedAt = firstTS
	}
	if !lastTS.IsZero() {
		s.LastActivity = lastTS
	}
	if s.Cwd == "" {
		// No transcript cwd matched the bucket (e.g. an old transcript, or
		// one that only recorded post-`cd` cwds). Use the first one seen so
		// the session still has a recoverable launch dir.
		s.Cwd = firstCwd
	}
	if s.ID == "" {
		s.ID = trimExt(filepath.Base(path))
	}
	if s.Title == "" {
		s.Title = "(untitled)"
	}
	return s, nil
}

func trimExt(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[:i]
		}
	}
	return name
}
