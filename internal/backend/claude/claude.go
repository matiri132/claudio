// Package claude implements backend.Backend by delegating to the
// existing internal/{claudefs,statusline,procs,mover,terminal}
// packages. This wrapper is the foundation of the multi-backend
// refactor: it lets the TUI talk to backend.Backend abstractly while
// the underlying code stays where it is. Later phases will move those
// packages under this directory and inline the logic; until then this
// file is a thin pass-through.
package claude

import (
	"context"
	"os/exec"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/matiri132/claudio/internal/backend"
	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/mover"
	"github.com/matiri132/claudio/internal/procs"
	"github.com/matiri132/claudio/internal/statusline"
	"github.com/matiri132/claudio/internal/terminal"
)

const backendName = "claude"

// Backend wraps the existing Claude-specific code as a backend.Backend.
// All exported methods are thin pass-throughs to the underlying
// packages so legacy call sites (main.go, TUI) keep working unchanged
// during the multi-backend transition.
type Backend struct{}

// New returns a fresh Claude backend. Safe to call multiple times.
func New() *Backend { return &Backend{} }

// Compile-time assertions that this type satisfies every interface it
// claims to. Catches breakage at build time when the backend package
// evolves its contracts.
var (
	_ backend.Backend           = (*Backend)(nil)
	_ backend.LiveDetector      = (*Backend)(nil)
	_ backend.TelemetryProvider = (*Backend)(nil)
	_ backend.Mover             = (*Backend)(nil)
)

func (*Backend) Name() string        { return backendName }
func (*Backend) DisplayName() string { return "Claude Code" }

// Detect reports whether the `claude` binary is in PATH and where its
// session storage lives. We don't probe `claude --version` to avoid an
// unnecessary fork on startup; the bin path alone is enough signal.
func (*Backend) Detect() backend.Installation {
	const bin = "claude"
	path, err := exec.LookPath(bin)
	return backend.Installation{
		Installed: err == nil,
		Bin:       path,
		Root:      claudefs.ProjectsRoot(),
	}
}

// ListSessions discovers and parses every JSONL under the Claude
// projects root. Sets Backend="claude" on each summary so downstream
// code can tell where a session came from. Honors ctx cancellation
// between parses (a single transcript can be 10s of MB).
func (*Backend) ListSessions(ctx context.Context) ([]domain.SessionSummary, error) {
	files, err := claudefs.ListJSONLs(claudefs.ProjectsRoot())
	if err != nil {
		return nil, err
	}
	out := make([]domain.SessionSummary, 0, len(files))
	for _, f := range files {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		default:
		}
		s, err := claudefs.ParseSummary(f)
		if err != nil {
			// Skip malformed transcripts rather than failing the whole
			// listing — matches the legacy behavior of the TUI loader.
			continue
		}
		s.Backend = backendName
		out = append(out, s)
	}
	return out, nil
}

// ParseSession is the single-file form of ListSessions for the
// watcher pipeline.
func (*Backend) ParseSession(path string) (domain.SessionSummary, error) {
	s, err := claudefs.ParseSummary(path)
	if err != nil {
		return s, err
	}
	s.Backend = backendName
	return s, nil
}

// Watch streams transcript change events. The legacy claudefs.Watch
// uses fsnotify.Op directly; we translate to backend.EventKind here so
// downstream code stays neutral.
func (*Backend) Watch(ctx context.Context, out chan<- backend.Event) error {
	inner := make(chan claudefs.Event, 32)
	errCh := make(chan error, 1)
	go func() {
		errCh <- claudefs.Watch(ctx, claudefs.ProjectsRoot(), inner)
		close(inner)
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errCh:
			return err
		case ev, ok := <-inner:
			if !ok {
				return <-errCh
			}
			select {
			case out <- backend.Event{Path: ev.Path, Kind: mapFsnotifyOp(ev.Op)}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
}

func mapFsnotifyOp(op fsnotify.Op) backend.EventKind {
	switch {
	case op&fsnotify.Create != 0:
		return backend.EventCreate
	case op&fsnotify.Remove != 0:
		return backend.EventDelete
	default:
		return backend.EventModify
	}
}

// Spawn launches `claude` (or `claude --resume <id>`) in a new
// terminal window using the existing terminal package.
func (*Backend) Spawn(cfg config.Config, opts backend.SpawnOptions) error {
	o := launch.Options{Cwd: opts.Cwd, SessionID: opts.SessionID, InitialPrompt: opts.InitialPrompt}
	if o.SessionID == "" {
		o.NewSessionID = launch.NewSessionID()
	}
	return terminal.Spawn(cfg, o)
}

// --- LiveDetector ---

// DetectLive scans /proc for `claude` processes. Linux-only; on other
// OSes the underlying procs.FindLiveProcesses returns an empty list.
func (*Backend) DetectLive() ([]backend.LiveProcess, error) {
	list, err := procs.FindLiveProcesses()
	if err != nil {
		return nil, err
	}
	out := make([]backend.LiveProcess, len(list))
	for i, p := range list {
		out[i] = backend.LiveProcess{PID: p.PID, Cwd: p.Cwd, SessionID: p.SessionID}
	}
	return out, nil
}

// --- TelemetryProvider ---

// Telemetry returns the Claude-specific telemetry wrapper. It speaks
// the statusline JSON cache Claude writes via the script claudio
// installs into ~/.claude/settings.json.
func (*Backend) Telemetry() backend.Telemetry { return claudeTelemetry{} }

type claudeTelemetry struct{}

func (claudeTelemetry) InstallHook() error   { return statusline.Install() }
func (claudeTelemetry) UninstallHook() error { return statusline.Uninstall() }
func (claudeTelemetry) IsInstalled() bool    { return statusline.IsInstalled() }

func (claudeTelemetry) ReadLatest() (*backend.Snapshot, time.Time, error) {
	d, mtime, err := statusline.ReadLatest()
	if err != nil || d == nil {
		return nil, mtime, err
	}
	return snapshotFromData(d), mtime, nil
}

func (claudeTelemetry) ReadForSession(id string) (*backend.Snapshot, time.Time, error) {
	d, mtime, err := statusline.ReadDataForSession(id)
	if err != nil || d == nil {
		return nil, mtime, err
	}
	return snapshotFromData(d), mtime, nil
}

// snapshotFromData maps Claude's statusline shape to the neutral
// backend.Snapshot. Both 5h and 7d windows are always emitted (Claude
// always writes both); future backends can emit 0..N windows.
func snapshotFromData(d *statusline.Data) *backend.Snapshot {
	snap := &backend.Snapshot{Model: d.Model.DisplayName}
	if d.ContextWindow.UsedPercentage != 0 {
		ctx := d.ContextWindow.UsedPercentage
		snap.ContextPct = &ctx
	}
	snap.RateLimits = []backend.Window{
		{Label: "5h", UsedPercentage: d.RateLimits.FiveHour.UsedPercentage, ResetsAt: d.RateLimits.FiveHour.ResetsAt},
		{Label: "7d", UsedPercentage: d.RateLimits.SevenDay.UsedPercentage, ResetsAt: d.RateLimits.SevenDay.ResetsAt},
	}
	return snap
}

// --- Mover ---

// Move re-homes a Claude session under newCwd by rewriting the cwd
// field of every JSONL line and relocating the file under the
// matching project directory. Pure pass-through to the existing
// mover package.
func (*Backend) Move(s domain.SessionSummary, newCwd string) (string, error) {
	return mover.Move(s, newCwd)
}
