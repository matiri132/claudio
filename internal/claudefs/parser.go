package claudefs

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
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
	Model string   `json:"model"`
	Usage rawUsage `json:"usage"`
	Role  string   `json:"role"`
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
			if !e.IsSidechain {
				s.UserMsgs++
				s.Turns++
			}
		case "assistant":
			if !e.IsSidechain {
				s.AssistantMsgs++
			}
			if len(e.Message) > 0 {
				var m rawMessage
				if err := json.Unmarshal(e.Message, &m); err == nil {
					// <synthetic> appears on auto-generated turns (errors,
					// compaction summaries). Don't let it overwrite the real
					// model already detected for this session.
					if m.Model != "" && m.Model != syntheticModel {
						s.Model = m.Model
					}
					s.InputTokens += m.Usage.InputTokens
					s.OutputTokens += m.Usage.OutputTokens
					s.CacheReadTokens += m.Usage.CacheReadInputTokens
					s.CacheCreationTokens += m.Usage.CacheCreationInputTokens
				}
			}
		}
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
