// Package boards keeps sets of sessions together with the arrangement of
// their windows, so they can be put away and brought back as they were.
//
// A board is born from a workspace: when a workspace holds two or more
// windows claudio opened for sessions and nothing else (claudio's own
// window aside), the next save takes it as an auto board. From then on the
// board follows its sessions: a session window that joins its workspace
// joins the board, one that leaves it leaves the board, and other windows
// on the workspace are ignored. When none of its windows is left the board
// is closed, and it can be resumed on a new, empty workspace with the same
// layout.
//
// Auto boards come and go: one that stays suspended or closed longer than
// [boards] auto_expire is dropped. The user saves a board to keep it; a
// saved board is never dropped on its own, and it still follows its
// sessions while its windows are open.
//
// Nothing here talks to the window manager directly: Observe, Suspend and
// Resume go through internal/wm.
package boards

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	// save replaces its sessions and layout with what is on its workspace.
	Open State = "open"
	// Suspended: the user put it away. Its windows were closed and its
	// processes ended; it waits to be resumed.
	Suspended State = "suspended"
	// Closed: its windows went away without a suspend (closed by hand, a
	// crash, a reboot). It keeps the last automatic save and can be
	// resumed like a suspended one.
	Closed State = "closed"
)

// Kind says whether the user kept the board.
type Kind string

const (
	// Auto: claudio found it on a workspace. It is dropped once it has been
	// suspended or closed for longer than [boards] auto_expire.
	Auto Kind = "auto"
	// Saved: the user kept it. It is never dropped on its own.
	Saved Kind = "saved"
)

// Member is a session of a board.
type Member struct {
	ID    string `json:"id"`
	Cwd   string `json:"cwd"`
	Title string `json:"title,omitempty"`
	// Workspace held the session's window at the last save.
	Workspace string `json:"workspace,omitempty"`
	// Project is the folder of the session's project in the session list,
	// and ProjectName its name there, when the board was saved.
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
}

// Window is the identity of the member's window.
func (m Member) Window() wm.WindowID { return wm.ForSession(m.ID) }

// Board is a set of sessions and the layout of their windows.
type Board struct {
	// ID identifies the board; it never changes.
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// State and Since: where the board is in its life, and since when.
	State State     `json:"state"`
	Since time.Time `json:"since"`
	// Workspace is where its windows were at the last save.
	Workspace string      `json:"workspace,omitempty"`
	Members   []Member    `json:"members"`
	Layouts   []wm.Layout `json:"layouts,omitempty"`
	// SavedAt is when the members and layout were last taken from the
	// screen.
	SavedAt time.Time `json:"saved_at"`
	// Project is the folder a board of the first file format belonged to,
	// read only to convert it.
	Project string `json:"project,omitempty"`
}

// IsSaved reports whether the user kept the board.
func (b Board) IsSaved() bool { return b.Kind == Saved }

// Frozen reports whether automatic saves leave the board alone: it was
// put away (or its windows went away) and waits to be resumed.
func (b Board) Frozen() bool { return b.State != Open }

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

// Projects lists the projects of the members, the one with most sessions
// first; ties keep member order.
func (b Board) Projects() []string {
	count := map[string]int{}
	var order []string
	for _, m := range b.Members {
		if m.Project == "" {
			continue
		}
		if count[m.Project] == 0 {
			order = append(order, m.Project)
		}
		count[m.Project]++
	}
	sort.SliceStable(order, func(i, j int) bool { return count[order[i]] > count[order[j]] })
	return order
}

// Label is the name a resumed board gives its new workspace: the board's
// name without the workspace an auto name ends with.
func (b Board) Label() string {
	name, _, _ := strings.Cut(b.Name, wsSep)
	return strings.TrimSpace(name)
}

// Has reports whether the session is a member.
func (b Board) Has(sessionID string) bool {
	for _, m := range b.Members {
		if m.ID == sessionID {
			return true
		}
	}
	return false
}

const wsSep = " · ws "

// AutoName is the name of an auto board: the project with most sessions on
// the board and the workspace, "acme-api · ws 3".
func AutoName(members []Member, workspace string) string {
	main := ""
	b := Board{Members: members}
	if ps := b.Projects(); len(ps) > 0 {
		for _, m := range members {
			if m.Project == ps[0] {
				main = m.ProjectName
				break
			}
		}
		if main == "" {
			main = filepath.Base(ps[0])
		}
	}
	if main == "" {
		main = "board"
	}
	if workspace == "" {
		return main
	}
	return main + wsSep + workspaceShort(workspace)
}

var leadingNumber = regexp.MustCompile(`^\d+`)

// workspaceShort is the number a workspace name starts with ("3" for
// "3: api"), or the whole name when it has none.
func workspaceShort(name string) string {
	if n := leadingNumber.FindString(strings.TrimSpace(name)); n != "" {
		return n
	}
	return strings.TrimSpace(name)
}

// Seen is one workspace at a save.
type Seen struct {
	Workspace string
	// Members are its session windows whose session claudio knows, in tree
	// order.
	Members []Member
	// Others counts the windows that are neither sessions nor claudio's
	// own.
	Others int
	// Layout is the arrangement of Members; nil when the window manager
	// cannot tell.
	Layout *wm.Layout
}

// startsBoard reports whether the workspace becomes a board when no board
// holds it: at least min sessions (one at the very least) and nothing
// else.
func (s Seen) startsBoard(min int) bool {
	return len(s.Members) >= max(min, 1) && s.Others == 0
}

// Policy is what the user configured for the automatic saves.
type Policy struct {
	// MinSessions alone on a workspace make a new board; below 1 counts
	// as 1.
	MinSessions int
	// KeepAuto is how long an auto board stays suspended or closed before
	// it is dropped; 0 keeps them.
	KeepAuto time.Duration
}

// OpenGrace is how long a board that was just opened keeps its state while
// none of its windows is on screen yet.
const OpenGrace = time.Minute

// Reconcile applies one automatic save and returns the new list:
//
//   - every open board takes the workspace that holds most of its members
//     now, with every session window on it; when two boards want the same
//     workspace, the one with more members there wins, then a saved one,
//     then the older one. Windows that are not sessions are ignored;
//   - an open board left with no workspace becomes closed and keeps its
//     last save, so it can be resumed after a reboot. A board opened less
//     than OpenGrace ago is spared: its windows may still be on their way;
//   - a suspended or closed board is left alone, even when windows of its
//     sessions are open: they are not the board until the user resumes it;
//   - a workspace no board holds, with p.MinSessions sessions or more and
//     nothing else, becomes a new auto board;
//   - an auto board suspended or closed for longer than p.KeepAuto is
//     dropped, unless p.KeepAuto is 0.
func Reconcile(boards []Board, seen []Seen, now time.Time, p Policy) []Board {
	out := append([]Board(nil), boards...)
	wsOf := map[string]string{}
	index := map[string]int{}
	for i, s := range seen {
		index[s.Workspace] = i
		for _, m := range s.Members {
			wsOf[m.ID] = s.Workspace
		}
	}

	type pick struct{ board, count int }
	claims := map[string][]pick{}
	for i, b := range out {
		if b.Frozen() {
			continue
		}
		if ws, n := bestWorkspace(b, wsOf); n > 0 {
			claims[ws] = append(claims[ws], pick{i, n})
		}
	}
	won := map[int]string{}
	for ws, list := range claims {
		w := list[0]
		for _, p := range list[1:] {
			if better(out[p.board], p.count, out[w.board], w.count) {
				w = p
			}
		}
		won[w.board] = ws
	}

	held := map[string]bool{}
	for i := range out {
		b := &out[i]
		if b.Frozen() {
			continue
		}
		if ws, ok := won[i]; ok {
			take(b, seen[index[ws]], now)
			held[ws] = true
			continue
		}
		if now.Sub(b.Since) >= OpenGrace {
			b.State, b.Since = Closed, now
		}
	}
	for _, s := range seen {
		if held[s.Workspace] || !s.startsBoard(p.MinSessions) {
			continue
		}
		b := Board{ID: newID(now, out), Kind: Auto, State: Open, Since: now}
		take(&b, s, now)
		out = append(out, b)
	}

	kept := out[:0]
	for _, b := range out {
		if p.KeepAuto > 0 && !b.IsSaved() && b.Frozen() && now.Sub(b.Since) > p.KeepAuto {
			continue
		}
		kept = append(kept, b)
	}
	return kept
}

// bestWorkspace is the workspace that holds most of the board's members
// now: on a tie, the board's own workspace, then the one of its earliest
// member.
func bestWorkspace(b Board, wsOf map[string]string) (string, int) {
	count := map[string]int{}
	var order []string
	for _, m := range b.Members {
		ws, ok := wsOf[m.ID]
		if !ok {
			continue
		}
		if count[ws] == 0 {
			order = append(order, ws)
		}
		count[ws]++
	}
	best, n := "", 0
	for _, ws := range order {
		if c := count[ws]; c > n || (c == n && ws == b.Workspace) {
			best, n = ws, c
		}
	}
	return best, n
}

// better reports whether board a, with n members on a workspace, should
// hold it rather than board b with m.
func better(a Board, n int, b Board, m int) bool {
	switch {
	case n != m:
		return n > m
	case a.IsSaved() != b.IsSaved():
		return a.IsSaved()
	case !a.Since.Equal(b.Since):
		return a.Since.Before(b.Since)
	}
	return a.ID < b.ID
}

// take copies a workspace into the board. A saved board keeps its name.
func take(b *Board, s Seen, now time.Time) {
	b.Workspace = s.Workspace
	b.Members = append([]Member(nil), s.Members...)
	b.Layouts = nil
	if s.Layout != nil {
		b.Layouts = []wm.Layout{*s.Layout}
	}
	b.SavedAt = now
	if !b.IsSaved() {
		b.Name = AutoName(b.Members, s.Workspace)
	}
}

// newID is a new board id: the time in base 36, made unique in list.
func newID(now time.Time, list []Board) string {
	base := strconv.FormatInt(now.UnixNano(), 36)
	used := map[string]bool{}
	for _, b := range list {
		used[b.ID] = true
	}
	id := base
	for n := 2; used[id]; n++ {
		id = base + "-" + strconv.Itoa(n)
	}
	return id
}

// edit applies fn to the board with the id and returns the new list.
func edit(boards []Board, id string, fn func(b *Board)) []Board {
	out := append([]Board(nil), boards...)
	for i := range out {
		if out[i].ID == id {
			fn(&out[i])
		}
	}
	return out
}

// SetState moves the board to state.
func SetState(boards []Board, id string, state State, now time.Time) []Board {
	return edit(boards, id, func(b *Board) {
		if b.State != state {
			b.State, b.Since = state, now
		}
	})
}

// SetKind saves the board (Saved) or lets it go back to Auto. An auto
// board takes its automatic name again at the next save.
func SetKind(boards []Board, id string, kind Kind) []Board {
	return edit(boards, id, func(b *Board) { b.Kind = kind })
}

// Rename names the board and saves it: an auto board would take its
// automatic name back at the next save.
func Rename(boards []Board, id, name string) []Board {
	return edit(boards, id, func(b *Board) { b.Name, b.Kind = strings.TrimSpace(name), Saved })
}

// Delete drops the board. Its sessions are not touched.
func Delete(boards []Board, id string) []Board {
	var out []Board
	for _, b := range boards {
		if b.ID != id {
			out = append(out, b)
		}
	}
	return out
}

// Find returns the board with the id.
func Find(boards []Board, id string) (Board, bool) {
	for _, b := range boards {
		if b.ID == id {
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

// Holding returns the board that holds the session: an open one before a
// suspended or closed one.
func Holding(boards []Board, sessionID string) (Board, bool) {
	for _, b := range Sorted(boards) {
		if b.Has(sessionID) {
			return b, true
		}
	}
	return Board{}, false
}

// Sorted returns the boards in the order the list shows them: open ones
// first, then suspended, then closed; within each, saved before auto, then
// by name.
func Sorted(boards []Board) []Board {
	rank := map[State]int{Open: 0, Suspended: 1, Closed: 2}
	out := append([]Board(nil), boards...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank[a.State] != rank[b.State] {
			return rank[a.State] < rank[b.State]
		}
		if a.IsSaved() != b.IsSaved() {
			return a.IsSaved()
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out
}

// file is the format of boards.json.
type file struct {
	Version int     `json:"version"`
	Boards  []Board `json:"boards"`
}

// fileVersion 2: boards of workspaces, with an id and a kind. Version 1
// had one board per project.
const fileVersion = 2

// migrate turns boards of the first format, one per project with members
// on any workspace, into one board per workspace. They come in saved:
// the first format never dropped a board on its own, so as auto boards
// every one closed for longer than [boards] auto_expire would vanish on
// the first save after an upgrade.
func migrate(old []Board) []Board {
	var out []Board
	for bi, b := range old {
		if b.ID != "" {
			out = append(out, b)
			continue
		}
		var order []string
		groups := map[string][]Member{}
		for _, m := range b.Members {
			if m.Project == "" {
				m.Project, m.ProjectName = b.Project, b.Name
			}
			if _, ok := groups[m.Workspace]; !ok {
				order = append(order, m.Workspace)
			}
			groups[m.Workspace] = append(groups[m.Workspace], m)
		}
		for k, ws := range order {
			nb := Board{
				ID:   fmt.Sprintf("%s-%d-%d", strconv.FormatInt(b.SavedAt.UnixNano(), 36), bi, k),
				Kind: Saved, State: b.State, Since: b.Since, SavedAt: b.SavedAt,
				Workspace: ws, Members: groups[ws],
				Name: AutoName(groups[ws], ws),
			}
			if nb.State == "" {
				nb.State = Closed
			}
			for _, l := range b.Layouts {
				if l.Workspace == ws {
					nb.Layouts = append(nb.Layouts, l)
				}
			}
			out = append(out, nb)
		}
	}
	return out
}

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
	if f.Version < fileVersion {
		// The first format is kept beside, once, before it is rewritten.
		bak := Path() + ".v1.bak"
		if _, err := os.Stat(bak); errors.Is(err, os.ErrNotExist) {
			_ = os.WriteFile(bak, data, 0o644)
		}
		return migrate(f.Boards), nil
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
