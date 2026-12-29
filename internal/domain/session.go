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

	// Status is what the session is doing right now, as reported by the
	// status hooks: one of the Status* constants, or "" when unknown (hooks
	// not installed, or the session never ran with them).
	Status string

	// StatusSince is when the session entered Status. Zero when Status is "".
	StatusSince time.Time

	// CustomTitle is the title the user gave the session (with /rename, a
	// title hook or claudio's :title). Empty when there is none; Title then
	// holds the one Claude generated.
	CustomTitle string

	// Tickets are the issue keys that prefix CustomTitle, in order
	// ("ACME-118 ACME-121 nightly ETL" -> ACME-118, ACME-121). The first
	// one is the main ticket.
	Tickets []string

	// ContextPct is the per-session context-window usage percentage as
	// reported by Claude on its last statusline render. Nil when no
	// statusline cache exists for this session.
	ContextPct *float64

	// CostUSD is what the session has cost so far, from the same
	// statusline cache. Nil when the cache has no cost.
	CostUSD *float64
}

// Session status values. They describe the last thing the session reported,
// not whether its process is alive (that is Live).
const (
	StatusWorking = "working" // Claude is running a turn
	StatusWaiting = "waiting" // Claude asked for a permission or an answer
	StatusDone    = "done"    // the turn finished and nobody looked yet
	StatusIdle    = "idle"    // nothing pending
)

func (s SessionSummary) TotalTokens() int {
	return s.InputTokens + s.OutputTokens + s.CacheReadTokens + s.CacheCreationTokens
}

func (s SessionSummary) DisplayPath() string {
	if s.Cwd != "" {
		return s.Cwd
	}
	return s.ProjectDecoded
}
