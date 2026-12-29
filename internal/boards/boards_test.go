package boards

import (
	"errors"
	"os"
	"reflect"
	"strings"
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
	idD = "dddddddd-0000-4000-8000-000000000004"
)

var pol = Policy{MinSessions: 2, KeepAuto: 72 * time.Hour}

func layoutOf(ws string, ids ...string) wm.Layout {
	root := wm.Node{Split: "h", Percent: 1}
	for _, id := range ids {
		root.Children = append(root.Children, wm.Node{Window: wm.ForSession(id).Role, Percent: 1 / float64(len(ids))})
	}
	return wm.Layout{Workspace: ws, Root: root}
}

// project of each fixture session: A and B are acme's, C and D globex's.
var projectOf = map[string][2]string{
	idA: {"/p/acme", "acme"}, idB: {"/p/acme", "acme"},
	idC: {"/p/globex", "globex"}, idD: {"/p/globex", "globex"},
}

// ws is a workspace at a save, with others windows that are not sessions.
func ws(name string, others int, ids ...string) Seen {
	l := layoutOf(name, ids...)
	s := Seen{Workspace: name, Others: others, Layout: &l}
	for _, id := range ids {
		p := projectOf[id]
		s.Members = append(s.Members, Member{ID: id, Cwd: p[0], Workspace: name, Project: p[0], ProjectName: p[1]})
	}
	return s
}

func ids(b Board) []string {
	var out []string
	for _, m := range b.Members {
		out = append(out, m.ID)
	}
	return out
}

func names(list []Board) []string {
	var out []string
	for _, b := range list {
		out = append(out, b.Name+":"+string(b.State)+":"+string(b.Kind))
	}
	return out
}

// A workspace with two or more sessions and nothing else becomes an auto
// board, named after its main project and the workspace; one session
// alone, or sessions beside a browser, do not.
func TestReconcileFindsBoards(t *testing.T) {
	got := Reconcile(nil, []Seen{
		ws("3", 0, idA, idB, idC),
		ws("4: web", 1, idD, "x"), // a browser beside the sessions
		ws("5", 0, idD),
	}, t0, pol)
	if len(got) != 1 {
		t.Fatalf("boards = %v, want one from workspace 3", names(got))
	}
	b := got[0]
	if b.Name != "acme · ws 3" || b.Kind != Auto || b.State != Open || b.Workspace != "3" || b.ID == "" {
		t.Fatalf("board = %+v", b)
	}
	if !reflect.DeepEqual(ids(b), []string{idA, idB, idC}) || len(b.Layouts) != 1 {
		t.Fatalf("members %v, layouts %+v", ids(b), b.Layouts)
	}
	if !reflect.DeepEqual(b.Projects(), []string{"/p/acme", "/p/globex"}) {
		t.Errorf("projects = %v", b.Projects())
	}
	if b.Label() != "acme" {
		t.Errorf("label = %q", b.Label())
	}
}

// An open board follows its sessions: one that joins its workspace joins
// the board, one that leaves leaves it, and windows that are not sessions
// no longer matter.
func TestReconcileFollowsSessions(t *testing.T) {
	list := Reconcile(nil, []Seen{ws("3", 0, idA, idB)}, t0, pol)
	id := list[0].ID
	t1 := t0.Add(2 * time.Minute)
	list = Reconcile(list, []Seen{ws("3", 2, idA, idC), ws("6", 0, idB)}, t1, pol)
	if len(list) != 1 || list[0].ID != id || !reflect.DeepEqual(ids(list[0]), []string{idA, idC}) || !list[0].SavedAt.Equal(t1) {
		t.Fatalf("after B left and C joined: %+v", list)
	}
	// The workspace was renamed and holds the sessions: the board goes
	// with them, and its auto name too.
	list = Reconcile(list, []Seen{ws("7: api", 0, idA, idC)}, t1.Add(time.Minute), pol)
	if list[0].ID != id || list[0].Workspace != "7: api" || list[0].Name != "acme · ws 7" {
		t.Fatalf("after the move: %+v", list[0])
	}
}

// Its windows gone, an open board is closed and kept; one just opened is
// spared; suspended and closed boards are left alone even when their
// sessions are open again.
func TestReconcileClosesAndFreezes(t *testing.T) {
	list := Reconcile(nil, []Seen{ws("3", 0, idA, idB)}, t0, pol)
	if got := Reconcile(list, nil, t0.Add(30*time.Second), pol); got[0].State != Open {
		t.Fatalf("a board just opened was closed: %+v", got[0])
	}
	t1 := t0.Add(5 * time.Minute)
	list = Reconcile(list, nil, t1, pol)
	if list[0].State != Closed || !list[0].Since.Equal(t1) || len(list[0].Members) != 2 {
		t.Fatalf("board with no windows = %+v", list[0])
	}
	// One of its sessions open again with another: a new auto board, the
	// closed one untouched.
	list = Reconcile(list, []Seen{ws("8", 0, idA, idC)}, t1.Add(time.Minute), pol)
	if len(list) != 2 || list[0].State != Closed || !reflect.DeepEqual(ids(list[0]), []string{idA, idB}) {
		t.Fatalf("closed board changed: %v", names(list))
	}
}

// Two open boards that want the same workspace: more members there wins,
// then a saved board.
func TestReconcileSharedWorkspace(t *testing.T) {
	a := Board{ID: "a", Kind: Auto, State: Open, Since: t0, Workspace: "3", Members: []Member{{ID: idA}, {ID: idB}}}
	s := Board{ID: "s", Kind: Saved, State: Open, Since: t0.Add(time.Second), Name: "mine", Workspace: "5", Members: []Member{{ID: idC}, {ID: idD}}}
	now := t0.Add(10 * time.Minute)
	// Every window moved to workspace 3: two of each board, the saved one
	// wins the tie; the auto one has no workspace left and closes.
	got := Reconcile([]Board{a, s}, []Seen{ws("3", 0, idA, idB, idC, idD)}, now, pol)
	byID := map[string]Board{}
	for _, b := range got {
		byID[b.ID] = b
	}
	if byID["s"].State != Open || len(byID["s"].Members) != 4 || byID["s"].Name != "mine" {
		t.Errorf("saved board = %+v", byID["s"])
	}
	if byID["a"].State != Closed {
		t.Errorf("auto board = %+v", byID["a"])
	}
}

// An auto board suspended or closed for longer than keepAuto is dropped;
// a saved one never is.
func TestReconcileExpiresAutoBoards(t *testing.T) {
	old := t0.Add(-100 * time.Hour)
	list := []Board{
		{ID: "auto", Kind: Auto, State: Closed, Since: old},
		{ID: "legacy", State: Suspended, Since: old}, // no kind: auto
		{ID: "fresh", Kind: Auto, State: Closed, Since: t0.Add(-time.Hour)},
		{ID: "saved", Kind: Saved, State: Closed, Since: old},
	}
	var got []string
	for _, b := range Reconcile(list, nil, t0, pol) {
		got = append(got, b.ID)
	}
	if !reflect.DeepEqual(got, []string{"fresh", "saved"}) {
		t.Errorf("kept %v, want fresh and saved", got)
	}
}

// With MinSessions 1, a session alone on its workspace is a board; below 1
// counts as 1, never as "every empty workspace".
func TestReconcileMinSessions(t *testing.T) {
	seen := []Seen{ws("3", 0, idA), ws("4", 1, idB), {Workspace: "5"}}
	for _, min := range []int{1, 0, -2} {
		got := Reconcile(nil, seen, t0, Policy{MinSessions: min})
		if len(got) != 1 || got[0].Name != "acme · ws 3" {
			t.Errorf("MinSessions %d: %v, want only workspace 3", min, names(got))
		}
	}
	if got := Reconcile(nil, []Seen{ws("3", 0, idA, idB)}, t0, Policy{MinSessions: 3}); len(got) != 0 {
		t.Errorf("MinSessions 3 took two sessions: %v", names(got))
	}
}

// KeepAuto 0 keeps auto boards whatever their age.
func TestReconcileKeepsAutoBoardsForever(t *testing.T) {
	list := []Board{{ID: "auto", Kind: Auto, State: Suspended, Since: t0.Add(-1000 * time.Hour)}}
	if got := Reconcile(list, nil, t0, Policy{MinSessions: 2}); len(got) != 1 {
		t.Errorf("an auto board was dropped with KeepAuto 0: %v", got)
	}
}

// A saved board keeps the name the user gave it; renaming saves an auto
// board; letting it go gives it its automatic name back at the next save.
func TestKindAndRename(t *testing.T) {
	list := Reconcile(nil, []Seen{ws("3", 0, idA, idB)}, t0, pol)
	id := list[0].ID
	list = Rename(list, id, "  sprint 42 ")
	if list[0].Name != "sprint 42" || !list[0].IsSaved() {
		t.Fatalf("renamed = %+v", list[0])
	}
	list = Reconcile(list, []Seen{ws("3", 0, idA, idB)}, t0.Add(time.Minute), pol)
	if list[0].Name != "sprint 42" {
		t.Fatalf("a save renamed the saved board: %q", list[0].Name)
	}
	list = SetKind(list, id, Auto)
	list = Reconcile(list, []Seen{ws("3", 0, idA, idB)}, t0.Add(2*time.Minute), pol)
	if list[0].Name != "acme · ws 3" || list[0].IsSaved() {
		t.Fatalf("back to auto = %+v", list[0])
	}
}

func TestFindDeleteSortedHolding(t *testing.T) {
	list := []Board{
		{ID: "1", Name: "zeta", State: Closed, Members: []Member{{ID: idA}}},
		{ID: "2", Name: "Beta", State: Open, Kind: Auto},
		{ID: "3", Name: "alpha", State: Suspended},
		{ID: "4", Name: "gamma", State: Open, Kind: Saved, Members: []Member{{ID: idA}}},
	}
	var got []string
	for _, b := range Sorted(list) {
		got = append(got, b.Name)
	}
	if !reflect.DeepEqual(got, []string{"gamma", "Beta", "alpha", "zeta"}) {
		t.Errorf("Sorted = %v", got)
	}
	if b, ok := FindByName(list, " beta "); !ok || b.ID != "2" {
		t.Errorf("FindByName = %+v %v", b, ok)
	}
	if b, ok := Holding(list, idA); !ok || b.ID != "4" {
		t.Errorf("Holding = %+v %v, want the open board", b, ok)
	}
	if _, ok := Find(Delete(list, "2"), "2"); ok {
		t.Error("Delete left the board")
	}
	if got := SetState(list, "3", Open, t0); got[2].State != Open || !got[2].Since.Equal(t0) || list[2].State != Suspended {
		t.Errorf("SetState = %+v (and must not touch the input)", got[2])
	}
}

func TestWorkspacesAndAutoName(t *testing.T) {
	b := Board{Members: []Member{{Workspace: "3"}, {Workspace: ""}, {Workspace: "5"}, {Workspace: "3"}}}
	if got := b.Workspaces(); !reflect.DeepEqual(got, []string{"3", "5"}) {
		t.Errorf("Workspaces = %v", got)
	}
	m := []Member{{Project: "/p/x/web"}}
	for ws, want := range map[string]string{"": "web", "docs": "web · ws docs", "12: api": "web · ws 12"} {
		if got := AutoName(m, ws); got != want {
			t.Errorf("AutoName(%q) = %q, want %q", ws, got, want)
		}
	}
}

func TestStoreRoundTrip(t *testing.T) {
	testkit.Home(t)
	if got, err := Load(); err != nil || got != nil {
		t.Fatalf("missing file: %v %v", got, err)
	}
	want := Reconcile(nil, []Seen{ws("3", 0, idA, idB)}, t0, pol)
	if _, err := Update(func([]Board) []Board { return want }); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Load = %+v, %v", got, err)
	}
	if data, _ := os.ReadFile(Path()); !strings.Contains(string(data), `"version": 2`) {
		t.Errorf("file version: %s", data)
	}
	if err := os.WriteFile(Path(), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(func(b []Board) []Board { return b }); err == nil {
		t.Error("a broken file must not be overwritten")
	}
}

// A file of the first format, one board per project, is split into one
// saved board per workspace, and kept beside once. Saved, because the
// first format kept boards for good: an automatic save must not drop one
// closed for weeks.
func TestLoadMigratesTheFirstFormat(t *testing.T) {
	testkit.Home(t)
	v1 := `{"version":1,"boards":[{"project":"/p/acme","name":"acme","state":"suspended",
	  "saved_at":"2026-12-10T10:00:00Z","since":"2026-12-10T11:00:00Z",
	  "members":[{"id":"` + idA + `","cwd":"/p/acme","workspace":"3"},{"id":"` + idB + `","cwd":"/p/acme","workspace":"5"},
	             {"id":"` + idC + `","cwd":"/p/acme","workspace":"3"}],
	  "layouts":[{"workspace":"3","root":{"split":"h"}},{"workspace":"5","root":{"split":"v"}}]}]}`
	if err := os.MkdirAll(strings.TrimSuffix(Path(), "/boards.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(v1), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("boards = %+v, want one per workspace", got)
	}
	a, b := got[0], got[1]
	if a.Name != "acme · ws 3" || a.Kind != Saved || a.State != Suspended || !reflect.DeepEqual(ids(a), []string{idA, idC}) ||
		len(a.Layouts) != 1 || a.Layouts[0].Root.Split != "h" || a.Members[0].Project != "/p/acme" || a.ID == "" {
		t.Errorf("first = %+v", a)
	}
	if b.Name != "acme · ws 5" || b.Layouts[0].Root.Split != "v" || b.ID == a.ID {
		t.Errorf("second = %+v", b)
	}
	if _, err := os.Stat(Path() + ".v1.bak"); err != nil {
		t.Errorf("first format not kept: %v", err)
	}
	if _, err := Update(func(l []Board) []Board { return l }); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(); !reflect.DeepEqual(again, got) {
		t.Errorf("migrated boards changed on rewrite:\n%+v\n%+v", again, got)
	}
	if kept := Reconcile(got, nil, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), pol); len(kept) != 2 {
		t.Errorf("an automatic save months later dropped migrated boards: %v", names(kept))
	}
}

// fakeWM is a window manager with every capability boards use.
type fakeWM struct {
	workspaces []wm.WorkspaceWindows
	closed     []string
	restored   []wm.Layout
	names      []string
	failNext   bool
}

func (f *fakeWM) Name() string            { return "fake" }
func (f *fakeWM) Focus(wm.WindowID) error { return nil }
func (f *fakeWM) Workspaces() ([]wm.WorkspaceWindows, error) {
	return f.workspaces, nil
}
func (f *fakeWM) Close(w wm.WindowID) error {
	f.closed = append(f.closed, w.Role)
	return nil
}

// Snapshot puts each window on the workspace the fake lists it on.
func (f *fakeWM) Snapshot(windows []wm.WindowID) ([]wm.Layout, error) {
	want := map[string]bool{}
	for _, w := range windows {
		want[w.Role] = true
	}
	var out []wm.Layout
	for _, w := range f.workspaces {
		var ids []string
		for _, p := range w.Sessions {
			if want[p.Window.Role] {
				ids = append(ids, p.SessionID())
			}
		}
		if len(ids) > 0 {
			out = append(out, layoutOf(w.Name, ids...))
		}
	}
	return out, nil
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

func place(ws string, ids ...string) []wm.Placement {
	var out []wm.Placement
	for _, id := range ids {
		out = append(out, wm.Placement{Window: wm.ForSession(id), Workspace: ws})
	}
	return out
}

func TestObserve(t *testing.T) {
	f := &fakeWM{workspaces: []wm.WorkspaceWindows{
		{Name: "3", Sessions: append(place("3", idA), wm.Placement{Window: wm.WindowID{Role: "claudio-unknown"}, Workspace: "3"}), Home: true},
		{Name: "5", Sessions: place("5", idB, idA), Others: 2}, // a second window of A
		{Name: "7", Others: 1},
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
	if len(seen) != 2 || seen[0].Workspace != "3" || len(seen[0].Members) != 1 || seen[0].Others != 0 {
		t.Fatalf("Observe = %+v", seen)
	}
	m := seen[1].Members
	if len(m) != 1 || m[0].ID != idB || m[0].Project != "/p/acme" || m[0].ProjectName != "acme" || seen[1].Others != 2 {
		t.Fatalf("workspace 5 = %+v", seen[1])
	}
	if seen[0].Layout == nil || seen[0].Layout.Workspace != "3" || seen[1].Layout == nil || seen[1].Layout.Workspace != "5" {
		t.Errorf("layouts: %+v / %+v", seen[0].Layout, seen[1].Layout)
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
	b := Board{Name: "acme · ws 3", Members: []Member{{ID: idA}, {ID: idB}, {ID: idC}}, Layouts: []wm.Layout{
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
