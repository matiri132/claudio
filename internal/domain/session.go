package domain

import "time"

type SessionSummary struct {
	// Backend is the identifier of the backend that owns this session
	// ("claude", and in the future "kimi", etc.). Empty for legacy code
	// paths that haven't been migrated yet; the multi-backend rollout
	// will eliminate empty values once every producer sets it.
	Backend string

	ID                  string
	Title               string
	ProjectEncoded      string
	ProjectDecoded      string
	Cwd                 string
	FilePath            string
	Model               string
	StartedAt           time.Time
	LastActivity        time.Time
	Turns               int
	UserMsgs            int
	AssistantMsgs       int
	InputTokens         int
	OutputTokens        int
	CacheReadTokens     int
	CacheCreationTokens int
	Live                bool
	LivePID             int
	SizeBytes           int64

	// ContextPct is the per-session context-window usage percentage as
	// reported by Claude on its last statusline render. Nil when no
	// statusline cache exists for this session.
	ContextPct *float64
}

func (s SessionSummary) TotalTokens() int {
	return s.InputTokens + s.OutputTokens + s.CacheReadTokens + s.CacheCreationTokens
}

func (s SessionSummary) DisplayPath() string {
	if s.Cwd != "" {
		return s.Cwd
	}
	return s.ProjectDecoded
}
