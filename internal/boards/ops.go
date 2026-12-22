package boards

import (
	"errors"
	"sort"
	"syscall"
	"time"

	"github.com/matiri132/claudio/internal/wm"
)

// ErrNoWindowList means the window manager cannot list workspaces with
// their windows, so there is nothing to build boards from.
var ErrNoWindowList = errors.New("boards need a window manager that can list windows by role (i3)")

// Session is what Observe needs to know about the session of a window.
type Session struct {
	Project string // project folder
	Name    string // project name
	Cwd     string
	Title   string
}

// Observe reads the screen: every workspace that holds a window claudio
// opened for a session, with those sessions, how many other windows share
// the workspace, and the layout of the sessions. lookup tells the project
// of a session id; windows of sessions it does not know (a new session
// with no transcript yet, or one in the trash) count neither as members
// nor as other windows.
func Observe(m wm.Manager, lookup func(id string) (Session, bool)) ([]Seen, error) {
	lister, ok := m.(wm.WorkspaceLister)
	if !ok {
		return nil, ErrNoWindowList
	}
	workspaces, err := lister.Workspaces()
	if err != nil {
		return nil, err
	}
	var out []Seen
	var windows []wm.WindowID
	member := map[string]bool{}
	for _, w := range workspaces {
		s := Seen{Workspace: w.Name, Others: w.Others}
		for _, p := range w.Sessions {
			id := p.SessionID()
			sess, ok := lookup(id)
			if !ok || member[id] {
				continue
			}
			member[id] = true
			s.Members = append(s.Members, Member{ID: id, Cwd: sess.Cwd, Title: sess.Title, Workspace: w.Name,
				Project: sess.Project, ProjectName: sess.Name})
			windows = append(windows, p.Window)
		}
		if len(s.Members) > 0 {
			out = append(out, s)
		}
	}
	lm, ok := m.(wm.LayoutManager)
	if !ok || len(windows) == 0 {
		return out, nil
	}
	layouts, err := lm.Snapshot(windows)
	if err != nil {
		return nil, err
	}
	for i := range out {
		for _, l := range layouts {
			if l.Workspace == out[i].Workspace {
				l := l
				out[i].Layout = &l
			}
		}
	}
	return out, nil
}

// Deps is the outside world of Suspend and Resume. Tests replace it.
type Deps struct {
	WM wm.Manager
	// Live returns the pid of every running session, by session id.
	Live func() (map[string]int, error)
	// Signal sends a signal to a process.
	Signal func(pid int, sig syscall.Signal) error
	// Sleep waits between checks of whether processes ended.
	Sleep func(time.Duration)
	// Spawn opens a terminal window that resumes the member's session.
	Spawn func(m Member) error
}

// Waits of Suspend: after closing the windows, and after SIGTERM.
const (
	pollEvery = 250 * time.Millisecond
	closeWait = 10 * time.Second
	termWait  = 5 * time.Second
)

// SuspendResult says what Suspend did.
type SuspendResult struct {
	// Closed is the number of windows closed.
	Closed int
	// Terminated lists sessions whose process outlived its window and got
	// SIGTERM.
	Terminated []string
	// Running lists sessions whose process is still running at the end:
	// ones that ignored SIGTERM, and ones whose window was not found,
	// which are never signalled (the session may have been resumed by
	// hand somewhere else).
	Running []string
}

// Suspend closes the window of every member, which ends its process, and
// waits for the processes to end. A process that outlives the window
// claudio closed gets SIGTERM. Claude Code writes the conversation as it
// goes, so what was said survives; a turn in progress is cut short.
func Suspend(d Deps, b Board) (SuspendResult, error) {
	var r SuspendResult
	closed := map[string]bool{}
	if closer, ok := d.WM.(wm.Closer); ok {
		for _, m := range b.Members {
			if closer.Close(m.Window()) == nil {
				closed[m.ID] = true
				r.Closed++
			}
		}
	}
	running := waitEnded(d, b.Members, closeWait)
	signalled := false
	for _, id := range sortedKeys(running) {
		if closed[id] && d.Signal(running[id], syscall.SIGTERM) == nil {
			r.Terminated = append(r.Terminated, id)
			signalled = true
		}
	}
	if signalled {
		running = waitEnded(d, b.Members, termWait)
	}
	r.Running = sortedKeys(running)
	return r, nil
}

// waitEnded polls until no member has a running process or the time is up,
// and returns the members still running, by id, with their pid.
func waitEnded(d Deps, members []Member, limit time.Duration) map[string]int {
	running := map[string]int{}
	for waited := time.Duration(0); ; waited += pollEvery {
		live, err := d.Live()
		if err != nil {
			return running
		}
		running = map[string]int{}
		for _, m := range members {
			if pid, ok := live[m.ID]; ok {
				running[m.ID] = pid
			}
		}
		if len(running) == 0 || waited >= limit {
			return running
		}
		d.Sleep(pollEvery)
	}
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ResumeResult says what Resume did.
type ResumeResult struct {
	// Workspaces are the new workspaces the layouts were rebuilt on.
	Workspaces []string
	// Opened is the number of sessions opened.
	Opened int
	// AlreadyOpen is the number of members that were running already and
	// were left where they are.
	AlreadyOpen int
	// LayoutErr is the first layout the window manager refused; the
	// sessions still open, wherever the window manager puts them.
	LayoutErr error
	// Failed are the sessions that could not be opened.
	Failed map[string]error
}

// Resume opens every member that is not running on new, empty workspaces:
// each saved layout is rebuilt on a workspace of its own with only the
// members that are opening, and each window takes its old place as it
// appears. Members that are running already stay where they are. When no
// layout applies, the members open side by side on one new workspace, so a
// resumed board never lands on a workspace that has windows.
func Resume(d Deps, b Board) (ResumeResult, error) {
	r := ResumeResult{Failed: map[string]error{}}
	live, err := d.Live()
	if err != nil {
		return r, err
	}
	var opening []Member
	want := map[string]bool{}
	for _, m := range b.Members {
		if _, ok := live[m.ID]; ok {
			r.AlreadyOpen++
			continue
		}
		opening = append(opening, m)
		want[m.Window().Role] = true
	}
	if len(opening) == 0 {
		return r, nil
	}
	if lm, ok := d.WM.(wm.LayoutManager); ok {
		for _, l := range b.Layouts {
			kept, ok := l.Only(func(role string) bool { return want[role] })
			if !ok {
				continue
			}
			ws, err := lm.Restore(kept, b.Label())
			if err != nil {
				if r.LayoutErr == nil {
					r.LayoutErr = err
				}
				continue
			}
			r.Workspaces = append(r.Workspaces, ws)
		}
		if len(r.Workspaces) == 0 {
			if ws, err := lm.Restore(sideBySide(opening), b.Label()); err == nil {
				r.Workspaces = append(r.Workspaces, ws)
			} else if r.LayoutErr == nil {
				r.LayoutErr = err
			}
		}
	}
	for _, m := range opening {
		if err := d.Spawn(m); err != nil {
			r.Failed[m.ID] = err
			continue
		}
		r.Opened++
	}
	return r, nil
}

// sideBySide is the layout of members that have none saved: one column
// each, of equal width.
func sideBySide(members []Member) wm.Layout {
	root := wm.Node{Split: "h", Percent: 1}
	for _, m := range members {
		root.Children = append(root.Children, wm.Node{Window: m.Window().Role, Percent: 1 / float64(len(members))})
	}
	return wm.Layout{Root: root}
}
