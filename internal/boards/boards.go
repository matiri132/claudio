// Package boards keeps the open sessions of each project together with the
// arrangement of their windows, so a whole project can be put away and
// brought back as it was.
//
// A board belongs to one project (a folder of the session list) and holds
// every session of that project that has a claudio window, on any
// workspace, plus one layout per workspace. claudio saves boards on its
// own every few minutes while it runs; the user suspends a board (its
// windows close and its processes end) and resumes it later on new, empty
// workspaces with the same layout.
//
// Nothing here talks to the window manager directly: Observe, Suspend and
// Resume go through internal/wm.
package boards

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/wm"
)

// State is where a board is in its life.
type State string

const (
	// Open: its windows were on screen at the last save. Every automatic
	// save replaces its sessions and layouts with what is on screen.
	Open State = "open"
	// Suspended: the user put it away. Its windows were closed and its
	// processes ended; it waits to be resumed.
	Suspended State = "suspended"
	// Closed: its windows went away without a suspend (closed by hand, a
	// crash, a reboot). It keeps the last automatic save and can be
	// resumed like a suspended one.
	Closed State = "closed"
)

// Member is a session of a board.
type Member struct {
	ID    string `json:"id"`
	Cwd   string `json:"cwd"`
	Title string `json:"title,omitempty"`
	// Workspace held the session's window at the last save; "" for the
	// scratchpad.
	Workspace string `json:"workspace,omitempty"`
}

// Window is the identity of the member's window.
func (m Member) Window() wm.WindowID { return wm.ForSession(m.ID) }

// Board is the saved state of one project's windows.
type Board struct {
	// Project is the project folder; it identifies the board.
	Project string `json:"project"`
	// Name is the project's name as shown in the list when it was saved.
	Name    string      `json:"name"`
	State   State       `json:"state"`
	Members []Member    `json:"members"`
	Layouts []wm.Layout `json:"layouts,omitempty"`
	// SavedAt is when the members and layouts were last taken from the
	// screen.
	SavedAt time.Time `json:"saved_at"`
	// Since is when the board entered State.
	Since time.Time `json:"since"`
}

// Workspaces lists the workspaces the members were on, in member order,
// without repeats.
func (b Board) Workspaces() []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range b.Members {
		if m.Workspace != "" && !seen[m.Workspace] {
			seen[m.Workspace] = true
			out = append(out, m.Workspace)
		}
	}
	return out
}

// Frozen reports whether automatic saves leave the board alone: it was
// put away (or its windows went away) and waits to be resumed.
func (b Board) Frozen() bool { return b.State != Open }

// Seen is what is on screen for one project at a save.
type Seen struct {
	Project string
	Name    string
	Members []Member
	Layouts []wm.Layout
}

// OpenGrace is how long a board that was just opened keeps its state while
// none of its windows is on screen yet.
const OpenGrace = time.Minute

// Reconcile applies one automatic save and returns the new list:
//
//   - a project on screen without a board gets an open board;
//   - an open board takes what is on screen for its project;
//   - an open board whose project has nothing on screen becomes closed and
//     keeps its last save, so it can be resumed after a reboot. A board
//     opened less than OpenGrace ago is spared: its windows may still be
//     on their way;
//   - a suspended or closed board is left alone, even when windows of its
//     project are open: they are not the board until the user resumes it
//     or saves it by hand. Otherwise opening one session of a suspended
//     board would overwrite the whole board with that one session.
func Reconcile(boards []Board, seen []Seen, now time.Time) []Board {
	out := append([]Board(nil), boards...)
	onScreen := map[string]Seen{}
	for _, s := range seen {
		onScreen[s.Project] = s
	}
	for i := range out {
		b := &out[i]
		s, ok := onScreen[b.Project]
		switch {
		case b.Frozen():
		case ok:
			take(b, s, now)
		case now.Sub(b.Since) >= OpenGrace:
			b.State, b.Since = Closed, now
		}
		delete(onScreen, b.Project)
	}
	for _, s := range seen {
		if _, ok := onScreen[s.Project]; !ok {
			continue
		}
		b := Board{Project: s.Project, State: Open, Since: now}
		take(&b, s, now)
		out = append(out, b)
	}
	return out
}

// take copies what is on screen into the board.
func take(b *Board, s Seen, now time.Time) {
	b.Name = s.Name
	b.Members = append([]Member(nil), s.Members...)
	b.Layouts = append([]wm.Layout(nil), s.Layouts...)
	b.SavedAt = now
}

// SaveNow replaces the board of s.Project with what is on screen and opens
// it, frozen or not: the user's explicit save wins over the automatic
// rules. It creates the board when there is none.
func SaveNow(boards []Board, s Seen, now time.Time) []Board {
	out := append([]Board(nil), boards...)
	for i := range out {
		if out[i].Project == s.Project {
			if out[i].State != Open {
				out[i].State, out[i].Since = Open, now
			}
			take(&out[i], s, now)
			return out
		}
	}
	b := Board{Project: s.Project, State: Open, Since: now}
	take(&b, s, now)
	return append(out, b)
}

// SetState moves the board of project to state.
func SetState(boards []Board, project string, state State, now time.Time) []Board {
	out := append([]Board(nil), boards...)
	for i := range out {
		if out[i].Project == project && out[i].State != state {
			out[i].State, out[i].Since = state, now
		}
	}
	return out
}

// Delete drops the board of project. Its sessions are not touched.
func Delete(boards []Board, project string) []Board {
	var out []Board
	for _, b := range boards {
		if b.Project != project {
			out = append(out, b)
		}
	}
	return out
}

// Find returns the board of project.
func Find(boards []Board, project string) (Board, bool) {
	for _, b := range boards {
		if b.Project == project {
			return b, true
		}
	}
	return Board{}, false
}

// FindByName returns the board whose name is name, ignoring case.
func FindByName(boards []Board, name string) (Board, bool) {
	for _, b := range boards {
		if strings.EqualFold(b.Name, strings.TrimSpace(name)) {
			return b, true
		}
	}
	return Board{}, false
}

// Sorted returns the boards in the order the list shows them: open ones
// first, then suspended, then closed; within each, by name.
func Sorted(boards []Board) []Board {
	rank := map[State]int{Open: 0, Suspended: 1, Closed: 2}
	out := append([]Board(nil), boards...)
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].State] != rank[out[j].State] {
			return rank[out[i].State] < rank[out[j].State]
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// file is the format of boards.json.
type file struct {
	Version int     `json:"version"`
	Boards  []Board `json:"boards"`
}

const fileVersion = 1

// Path is where boards are kept: data, not configuration.
func Path() string { return filepath.Join(pathutil.DataDir(), "boards.json") }

// mu serialises read-modify-write cycles inside this process: the
// automatic save and a suspend can run at the same time.
var mu sync.Mutex

// Load reads the boards. A missing file is an empty list.
func Load() ([]Board, error) {
	mu.Lock()
	defer mu.Unlock()
	return load()
}

func load() ([]Board, error) {
	data, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return f.Boards, nil
}

// Update reads the boards, applies fn and writes the result atomically.
func Update(fn func([]Board) []Board) ([]Board, error) {
	mu.Lock()
	defer mu.Unlock()
	boards, err := load()
	if err != nil {
		return nil, err
	}
	boards = fn(boards)
	return boards, save(boards)
}

func save(boards []Board) error {
	data, err := json.MarshalIndent(file{Version: fileVersion, Boards: boards}, "", "  ")
	if err != nil {
		return err
	}
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".boards-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
