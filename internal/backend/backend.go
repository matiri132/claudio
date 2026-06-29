// Package backend defines the contract a session-source backend must
// satisfy for claudio to manage its sessions. Backends are independent
// of the TUI and of each other; they're registered at startup and the
// TUI iterates the registry to discover what's available.
//
// The mandatory contract (Backend) is intentionally small: name +
// detection + session discovery + spawn. Optional capabilities (live
// process detection, telemetry, move-between-cwds) are expressed as
// optional interfaces — call sites type-assert and gracefully skip
// when a backend doesn't implement them.
//
// This package is the abstraction layer between the TUI and concrete
// backends (claude/, in the future kimi/). It imports config and
// domain only — no backend-specific code is allowed here.
package backend

import (
	"context"
	"time"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
)

// Backend is the mandatory contract every session source must satisfy.
// Optional capabilities live in sibling interfaces (LiveDetector,
// TelemetryProvider, Mover) — callers type-assert before invoking.
type Backend interface {
	// Name is the stable, lowercase identifier ("claude", "kimi").
	// Used as the prefix in metadata keys and as the value of
	// domain.SessionSummary.Backend.
	Name() string

	// DisplayName is the human label for UI banners and badges.
	DisplayName() string

	// Detect reports whether the backend's CLI is installed on this
	// host, with optional version + storage-root info. Backends
	// returning Installed=false are still registered but the TUI may
	// hide them or show a "not installed" hint.
	Detect() Installation

	// ListSessions enumerates the sessions this backend knows about.
	// Implementations should honor ctx for cancellation.
	ListSessions(ctx context.Context) ([]domain.SessionSummary, error)

	// ParseSession reads a single transcript path and returns its
	// summary. Used by the watcher pipeline when a single file changes.
	ParseSession(path string) (domain.SessionSummary, error)

	// Watch streams change events (create / modify / delete) for the
	// backend's session storage until ctx is cancelled.
	Watch(ctx context.Context, out chan<- Event) error

	// Spawn launches the backend's CLI in a new terminal window.
	// SessionID == "" means start a fresh session; non-empty means
	// resume. InitialPrompt is optional and may be ignored by backends
	// whose CLI doesn't accept a positional prompt argument.
	Spawn(cfg config.Config, opts SpawnOptions) error
}

// Installation describes whether and how the backend is present on
// this host. Returned by Backend.Detect().
type Installation struct {
	Installed bool
	Version   string // best-effort, "" if unknown
	Root      string // storage root path, informational
	Bin       string // resolved binary path (or expected name)
}

// SpawnOptions parameterizes Backend.Spawn.
type SpawnOptions struct {
	Cwd           string
	SessionID     string // "" for fresh session
	InitialPrompt string // optional first message
}

// EventKind classifies a filesystem change emitted by Backend.Watch.
type EventKind int

const (
	EventCreate EventKind = iota + 1
	EventModify
	EventDelete
)

// Event is a single filesystem-change notification from a backend's
// Watch loop. Path points at the transcript file; Kind classifies the
// change. Backends translate from their native event source (fsnotify,
// inotify, polling) into this neutral form.
type Event struct {
	Path string
	Kind EventKind
}

// LiveProcess represents a running CLI process for some backend.
// Returned by the optional LiveDetector capability.
type LiveProcess struct {
	PID       int
	Cwd       string
	SessionID string // best-effort; "" when not derivable from the process alone
}

// LiveDetector is the optional capability for finding running CLI
// processes that match this backend. Implementations are typically
// platform-specific (/proc on Linux, ps on macOS).
type LiveDetector interface {
	DetectLive() ([]LiveProcess, error)
}

// TelemetryProvider is the optional capability for surfacing
// rate-limits / quotas / context window data. Backends without an
// equivalent of Claude's statusline JSON simply don't implement this
// interface and the UI hides the gauges for them.
type TelemetryProvider interface {
	Telemetry() Telemetry
}

// Telemetry encapsulates hook install/uninstall + cached snapshot
// reading. Returned by TelemetryProvider.Telemetry(). Returned values
// are nil-safe — readers should check both error and the returned
// pointer.
type Telemetry interface {
	InstallHook() error
	UninstallHook() error
	IsInstalled() bool
	ReadLatest() (*Snapshot, time.Time, error)
	ReadForSession(id string) (*Snapshot, time.Time, error)
}

// Snapshot is the backend-agnostic shape of telemetry data. Backends
// fill what they have; missing fields are left zero/nil so callers can
// decide whether to render them.
type Snapshot struct {
	Model      string
	ContextPct *float64 // nil when unsupported
	RateLimits []Window
}

// Window is one rate-limit window in a Snapshot. Label is the
// human-friendly name ("5h", "7d", "1min"); ResetsAt is a Unix
// timestamp or 0 when not exposed by the backend.
type Window struct {
	Label          string
	UsedPercentage float64
	ResetsAt       int64
}

// Mover is the optional capability for re-homing a session under a
// new cwd. Claude supports it because its transcripts carry the cwd
// inline; not all backends will.
type Mover interface {
	Move(s domain.SessionSummary, newCwd string) (newPath string, err error)
}
