package boards

import (
	"errors"
	"os"
	"reflect"
	"syscall"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/wm"
)

var t0 = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

const (
	idA = "aaaaaaaa-0000-4000-8000-000000000001"
	idB = "bbbbbbbb-0000-4000-8000-000000000002"
	idC = "cccccccc-0000-4000-8000-000000000003"
)

func layoutOf(ws string, ids ...string) wm.Layout {
	root := wm.Node{Split: "h", Percent: 1}
	for _, id := range ids {
		root.Children = append(root.Children, wm.Node{Window: wm.ForSession(id).Role, Percent: 1 / float64(len(ids))})
	}
	return wm.Layout{Workspace: ws, Root: root}
}

func seenOf(project, ws string, ids ...string) Seen {
	s := Seen{Project: project, Name: "acme", Layouts: []wm.Layout{layoutOf(ws, ids...)}}
	for _, id := range ids {
		s.Members = append(s.Members, Member{ID: id, Cwd: project, Workspace: ws})
	}
	return s
}

func TestReconcile(t *testing.T) {
	// First save: a project on screen gets an open board.
	boards := Reconcile(nil, []Seen{seenOf("/p/acme", "3", idA, idB)}, t0)
	if len(boards) != 1 || boards[0].State != Open || len(boards[0].Members) != 2 || !boards[0].SavedAt.Equal(t0) {
		t.Fatalf("first save = %+v", boards)
	}

	// The user closes one window: the next save follows the screen.
	t1 := t0.Add(2 * time.Minute)
	boards = Reconcile(boards, []Seen{seenOf("/p/acme", "3", idA)}, t1)
	if len(boards[0].Members) != 1 || !boards[0].SavedAt.Equal(t1) {
		t.Fatalf("second save = %+v", boards[0])
	}

	// Nothing on screen (closed by hand, reboot): closed, last save kept.
	t2 := t1.Add(2 * time.Minute)
	boards = Reconcile(boards, nil, t2)
	if boards[0].State != Closed || !boards[0].Since.Equal(t2) || len(boards[0].Members) != 1 || !boards[0].SavedAt.Equal(t1) {
		t.Fatalf("after closing = %+v", boards[0])
	}

	// One session of the closed board opened by hand: the board is frozen
	// and keeps what it had.
	boards = Reconcile(boards, []Seen{seenOf("/p/acme", "5", idC)}, t2.Add(time.Minute))
	if boards[0].State != Closed || boards[0].Members[0].ID != idA {
		t.Fatalf("frozen board changed: %+v", boards[0])
	}

	// An explicit save takes the screen and opens it again.
	boards = SaveNow(boards, seenOf("/p/acme", "5", idC), t2.Add(2*time.Minute))
	if boards[0].State != Open || boards[0].Members[0].ID != idC {
		t.Fatalf("SaveNow = %+v", boards[0])
	}
}

func TestReconcileSparesABoardJustOpened(t *testing.T) {
	boards := SetState([]Board{{Project: "/p/acme", State: Suspended, Since: t0}}, "/p/acme", Open, t0)
	// Resumed: its windows are not on screen yet.
	boards = Reconcile(boards, nil, t0.Add(10*time.Second))
	if boards[0].State != Open {
		t.Fatalf("a board resumed 10s ago was closed: %+v", boards[0])
	}
	boards = Reconcile(boards, nil, t0.Add(OpenGrace))
	if boards[0].State != Closed {
		t.Fatalf("after the grace period: %+v", boards[0])
	}
}

func TestReconcileLeavesSuspendedBoardsAlone(t *testing.T) {
	boards := []Board{{Project: "/p/acme", Name: "acme", State: Suspended, Since: t0, Members: []Member{{ID: idA}}}}
	got := Reconcile(boards, nil, t0.Add(time.Hour))
	if !reflect.DeepEqual(got, boards) {
		t.Errorf("suspended board changed: %+v", got)
	}
}

func TestDeleteFindSorted(t *testing.T) {
	boards := []Board{
		{Project: "/p/z", Name: "zeta", State: Closed},
		{Project: "/p/b", Name: "Beta", State: Open},
		{Project: "/p/a", Name: "alpha", State: Suspended},
		{Project: "/p/c", Name: "gamma", State: Open},
	}
	var names []string
	for _, b := range Sorted(boards) {
		names = append(names, b.Name)
	}
	if !reflect.DeepEqual(names, []string{"Beta", "gamma", "alpha", "zeta"}) {
		t.Errorf("Sorted = %v", names)
	}
	if b, ok := FindByName(boards, " beta "); !ok || b.Project != "/p/b" {
		t.Errorf("FindByName = %+v %v", b, ok)
	}
	if _, ok := Find(Delete(boards, "/p/b"), "/p/b"); ok {
		t.Error("Delete left the board")
	}
}

func TestWorkspaces(t *testing.T) {
	b := Board{Members: []Member{{Workspace: "3"}, {Workspace: ""}, {Workspace: "5"}, {Workspace: "3"}}}
	if got := b.Workspaces(); !reflect.DeepEqual(got, []string{"3", "5"}) {
		t.Errorf("Workspaces = %v", got)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	testkit.Home(t)
	if got, err := Load(); err != nil || got != nil {
		t.Fatalf("missing file: %v %v", got, err)
	}
	want := Reconcile(nil, []Seen{seenOf("/p/acme", "3", idA, idB)}, t0)
	if _, err := Update(func([]Board) []Board { return want }); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	if err := os.WriteFile(Path(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(func(b []Board) []Board { return b }); err == nil {
		t.Error("a broken file must not be overwritten")
	}
}

// fakeWM is a window manager with every capability boards use.
type fakeWM struct {
	windows  []wm.Placement
	closed   []string
	restored []wm.Layout
	names    []string
	failNext bool
}

func (f *fakeWM) Name() string            { return "fake" }
func (f *fakeWM) Focus(wm.WindowID) error { return nil }
func (f *fakeWM) Windows() ([]wm.Placement, error) {
	return f.windows, nil
}
func (f *fakeWM) Close(w wm.WindowID) error {
	f.closed = append(f.closed, w.Role)
	return nil
}
func (f *fakeWM) Snapshot(windows []wm.WindowID) ([]wm.Layout, error) {
	var ids []string
	for _, w := range windows {
		ids = append(ids, w.Role[len(wm.RolePrefix):])
	}
	return []wm.Layout{layoutOf("3", ids...)}, nil
}
func (f *fakeWM) Restore(l wm.Layout, name string) (string, error) {
	if f.failNext {
		f.failNext = false
		return "", errors.New("refused")
	}
	f.restored = append(f.restored, l)
	ws := "9: " + name
	f.names = append(f.names, ws)
	return ws, nil
}

func TestObserve(t *testing.T) {
	f := &fakeWM{windows: []wm.Placement{
		{Window: wm.ForSession(idA), Workspace: "3"},
		{Window: wm.WindowID{Role: "claudio-unknown"}, Workspace: "3"},
		{Window: wm.ForSession(idB), Workspace: "5"},
		{Window: wm.ForSession(idA), Workspace: "4"}, // a second window of the same session
	}}
	lookup := func(id string) (Session, bool) {
		switch id {
		case idA, idB:
			return Session{Project: "/p/acme", Name: "acme", Cwd: "/p/acme", Title: "t-" + id[:1]}, true
		}
		return Session{}, false
	}
	seen, err := Observe(f, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || len(seen[0].Members) != 2 || seen[0].Members[1].Workspace != "5" || len(seen[0].Layouts) != 1 {
		t.Fatalf("Observe = %+v", seen)
	}
	if _, err := Observe(focusOnly{}, lookup); !errors.Is(err, ErrNoWindowList) {
		t.Errorf("manager without a window list: %v", err)
	}
}

type focusOnly struct{}

func (focusOnly) Name() string            { return "x11" }
func (focusOnly) Focus(wm.WindowID) error { return nil }

// procs simulates the running sessions: each check of Live advances the
// clock, and a session ends after its window closed and a number of checks.
type procs struct {
	live     map[string]int
	endAfter map[string]int // checks left before the process ends; -1 never on its own
	signals  []int
}

func (p *procs) Live() (map[string]int, error) {
	out := map[string]int{}
	for id, pid := range p.live {
		if n := p.endAfter[id]; n == 0 {
			delete(p.live, id)
			continue
		} else if n > 0 {
			p.endAfter[id] = n - 1
		}
		out[id] = pid
	}
	return out, nil
}

func (p *procs) Signal(pid int, sig syscall.Signal) error {
	p.signals = append(p.signals, pid)
	for id, q := range p.live {
		if q == pid && sig == syscall.SIGTERM {
			p.endAfter[id] = 0
		}
	}
	return nil
}

func TestSuspend(t *testing.T) {
	f := &fakeWM{}
	p := &procs{
		live:     map[string]int{idA: 101, idB: 102, idC: 103},
		endAfter: map[string]int{idA: 1, idB: -1, idC: -1},
	}
	sleeps := 0
	d := Deps{WM: f, Live: p.Live, Signal: p.Signal, Sleep: func(time.Duration) { sleeps++ }}
	b := Board{Members: []Member{{ID: idA}, {ID: idB}}}
	r, err := Suspend(d, b)
	if err != nil {
		t.Fatal(err)
	}
	// Both windows closed; A ended on its own, B needed SIGTERM; C is not
	// a member and was not touched.
	if r.Closed != 2 || !reflect.DeepEqual(r.Terminated, []string{idB}) || len(r.Running) != 0 {
		t.Errorf("Suspend = %+v", r)
	}
	if !reflect.DeepEqual(p.signals, []int{102}) || p.live[idC] != 103 {
		t.Errorf("signals = %v, live = %v", p.signals, p.live)
	}
	if sleeps == 0 {
		t.Error("Suspend did not wait for the processes")
	}
}

// closeSome closes only the windows it was told exist.
type closeSome struct {
	fakeWM
	exists map[string]bool
}

func (c *closeSome) Close(w wm.WindowID) error {
	if !c.exists[w.Role] {
		return wm.ErrNotFound
	}
	return c.fakeWM.Close(w)
}

func TestSuspendSignalsOnlyClosedWindows(t *testing.T) {
	p := &procs{live: map[string]int{idA: 101, idB: 102}, endAfter: map[string]int{idA: -1, idB: -1}}
	w := &closeSome{exists: map[string]bool{wm.ForSession(idA).Role: true}}
	d := Deps{WM: w, Live: p.Live, Signal: p.Signal, Sleep: func(time.Duration) {}}
	r, _ := Suspend(d, Board{Members: []Member{{ID: idA}, {ID: idB}}})
	// B has no window: it may run somewhere the user opened it; never signalled.
	if !reflect.DeepEqual(p.signals, []int{101}) || !reflect.DeepEqual(r.Running, []string{idB}) || r.Closed != 1 {
		t.Errorf("signals %v, result %+v", p.signals, r)
	}
}

func TestSuspendReportsSurvivors(t *testing.T) {
	p := &procs{live: map[string]int{idA: 101}, endAfter: map[string]int{idA: -1}}
	d := Deps{WM: &fakeWM{}, Live: p.Live, Signal: func(int, syscall.Signal) error { return nil }, Sleep: func(time.Duration) {}}
	r, _ := Suspend(d, Board{Members: []Member{{ID: idA}}})
	if !reflect.DeepEqual(r.Running, []string{idA}) {
		t.Errorf("Running = %v", r.Running)
	}
}

func TestResume(t *testing.T) {
	f := &fakeWM{}
	var spawned []string
	d := Deps{
		WM:    f,
		Live:  func() (map[string]int, error) { return map[string]int{idB: 102}, nil },
		Spawn: func(m Member) error { spawned = append(spawned, m.ID); return nil },
	}
	b := Board{Name: "acme", Members: []Member{{ID: idA}, {ID: idB}, {ID: idC}}, Layouts: []wm.Layout{
		layoutOf("3", idA, idB), layoutOf("5", idC),
	}}
	r, err := Resume(d, b)
	if err != nil {
		t.Fatal(err)
	}
	// B is running: left alone, and taken out of the first layout so no
	// empty slot waits for it.
	if r.Opened != 2 || r.AlreadyOpen != 1 || !reflect.DeepEqual(spawned, []string{idA, idC}) {
		t.Errorf("Resume = %+v, spawned %v", r, spawned)
	}
	if len(f.restored) != 2 || !reflect.DeepEqual(f.restored[0].Windows(), []string{wm.ForSession(idA).Role}) {
		t.Errorf("restored = %+v", f.restored)
	}
	if !reflect.DeepEqual(r.Workspaces, []string{"9: acme", "9: acme"}) {
		t.Errorf("workspaces = %v", r.Workspaces)
	}
}

func TestResumeWithoutLayoutsOpensOnANewWorkspace(t *testing.T) {
	f := &fakeWM{}
	d := Deps{WM: f, Live: func() (map[string]int, error) { return nil, nil }, Spawn: func(Member) error { return nil }}
	r, _ := Resume(d, Board{Name: "acme", Members: []Member{{ID: idA}, {ID: idB}}})
	if len(f.restored) != 1 || len(f.restored[0].Windows()) != 2 || f.restored[0].Root.Children[0].Percent != 0.5 {
		t.Errorf("restored = %+v", f.restored)
	}
	if r.Opened != 2 {
		t.Errorf("Opened = %d", r.Opened)
	}
}

func TestResumeKeepsOpeningWhenALayoutIsRefused(t *testing.T) {
	f := &fakeWM{failNext: true}
	n := 0
	d := Deps{WM: f, Live: func() (map[string]int, error) { return nil, nil }, Spawn: func(Member) error { n++; return nil }}
	r, _ := Resume(d, Board{Name: "acme", Members: []Member{{ID: idA}}, Layouts: []wm.Layout{layoutOf("3", idA)}})
	if r.LayoutErr == nil || n != 1 {
		t.Errorf("Resume = %+v, spawned %d", r, n)
	}
	// The saved layout failed: the fallback still gave it an empty workspace.
	if len(r.Workspaces) != 1 {
		t.Errorf("workspaces = %v", r.Workspaces)
	}
}

func TestResumeNothingToOpen(t *testing.T) {
	f := &fakeWM{}
	d := Deps{WM: f, Live: func() (map[string]int, error) { return map[string]int{idA: 1}, nil }}
	r, _ := Resume(d, Board{Members: []Member{{ID: idA}}})
	if r.AlreadyOpen != 1 || len(f.restored) != 0 {
		t.Errorf("Resume = %+v", r)
	}
}
