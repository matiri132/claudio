package notify

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/matiri132/claudio/internal/domain"
)

func st(id, status string) SessionState {
	return SessionState{ID: id, Status: status, Title: "title of " + id, Project: "acme-api"}
}

func ids(ev []Event) []string {
	var out []string
	for _, e := range ev {
		kind := "done"
		if e.Urgent {
			kind = "waiting"
		}
		out = append(out, e.SessionID+":"+kind)
	}
	return out
}

func TestTrackerTransitions(t *testing.T) {
	tr := NewTracker()
	steps := []struct {
		name string
		in   []SessionState
		want []string
	}{
		{"first observation never notifies",
			[]SessionState{st("a", domain.StatusWaiting), st("b", domain.StatusWorking), st("c", domain.StatusDone)}, nil},
		{"no change, no event",
			[]SessionState{st("a", domain.StatusWaiting), st("b", domain.StatusWorking), st("c", domain.StatusDone)}, nil},
		{"working -> done notifies; waiting -> working does not",
			[]SessionState{st("a", domain.StatusWorking), st("b", domain.StatusDone), st("c", domain.StatusDone)}, []string{"b:done"}},
		{"working -> waiting notifies as urgent",
			[]SessionState{st("a", domain.StatusWaiting), st("b", domain.StatusDone), st("c", domain.StatusDone)}, []string{"a:waiting"}},
		{"waiting -> done notifies",
			[]SessionState{st("a", domain.StatusDone), st("b", domain.StatusDone), st("c", domain.StatusDone)}, []string{"a:done"}},
		{"done -> idle and status cleared: nothing",
			[]SessionState{st("a", domain.StatusIdle), st("b", ""), st("c", domain.StatusDone)}, nil},
		{"new session already waiting notifies; new session already done does not",
			[]SessionState{st("a", domain.StatusIdle), st("d", domain.StatusWaiting), st("e", domain.StatusDone)}, []string{"d:waiting"}},
		{"idle -> done (no work seen) does not notify",
			[]SessionState{st("a", domain.StatusDone), st("d", domain.StatusWaiting), st("e", domain.StatusDone)}, nil},
	}
	for _, s := range steps {
		if got := ids(tr.Observe(s.in)); !reflect.DeepEqual(got, s.want) {
			t.Fatalf("%s: events = %v, want %v", s.name, got, s.want)
		}
	}
}

// A session that disappears and comes back is new again, not a transition
// from the status it had before it left.
func TestTrackerForgetsGoneSessions(t *testing.T) {
	tr := NewTracker()
	tr.Observe([]SessionState{st("a", domain.StatusWorking)})
	tr.Observe(nil)
	if got := tr.Observe([]SessionState{st("a", domain.StatusDone)}); len(got) != 0 {
		t.Errorf("returning session produced %v", ids(got))
	}
}

func TestEventText(t *testing.T) {
	tr := NewTracker()
	tr.Observe([]SessionState{{ID: "a", Status: domain.StatusWorking, Title: "ACME-118 nightly ETL", Project: "acme-api"}})
	ev := tr.Observe([]SessionState{{ID: "a", Status: domain.StatusWaiting, Title: "ACME-118 nightly ETL", Project: "acme-api"}})
	if len(ev) != 1 || ev[0].Title != "acme-api: needs your answer" || ev[0].Body != "ACME-118 nightly ETL" {
		t.Errorf("event = %+v", ev)
	}
	tr2 := NewTracker()
	tr2.Observe(nil)
	ev = tr2.Observe([]SessionState{{ID: "b", Status: domain.StatusWaiting}})
	if len(ev) != 1 || ev[0].Title != "Claude needs your answer" {
		t.Errorf("event without project = %+v", ev)
	}
}

func TestArgv(t *testing.T) {
	e := Event{Title: "-rf / $(id)", Body: "it's `quoted`", Urgent: true}
	got := Sender{}.Argv(e)
	want := []string{"notify-send", "--app-name=claudio", "--urgency=critical", "--", "-rf / $(id)", "it's `quoted`"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Argv = %q, want %q", got, want)
	}
	e.Urgent = false
	if got := (Sender{}).Argv(e); got[2] != "--urgency=normal" {
		t.Errorf("urgency = %q", got[2])
	}
	custom := Sender{Command: []string{"/usr/bin/my-notifier", "--flag"}}
	want = []string{"/usr/bin/my-notifier", "--flag", "-rf / $(id)", "it's `quoted`"}
	if got := custom.Argv(e); !reflect.DeepEqual(got, want) {
		t.Errorf("custom Argv = %q, want %q", got, want)
	}
	if len(custom.Command) != 2 {
		t.Error("Argv modified the configured command")
	}
}

func TestSend(t *testing.T) {
	var got []string
	s := Sender{run: func(argv []string) (string, error) { got = argv; return "", nil }}
	if err := s.Send(Event{Title: "t", Body: "b"}); err != nil || got[0] != "notify-send" {
		t.Errorf("Send: err=%v argv=%q", err, got)
	}
	boom := errors.New("boom")
	s.run = func([]string) (string, error) { return "", boom }
	if err := s.Send(Event{}); !errors.Is(err, boom) {
		t.Errorf("error not returned: %v", err)
	}
	missing := Sender{Command: []string{"claudio-no-such-notifier"}}
	if err := missing.Send(Event{Title: "t"}); err == nil {
		t.Error("missing notifier: want an error")
	}
}

func TestOnWorkspace(t *testing.T) {
	e := Event{Title: "acme-api: finished"}
	if got := e.OnWorkspace("2").Title; got != "(2) acme-api: finished" {
		t.Errorf("title = %q", got)
	}
	if got := e.OnWorkspace(" ").Title; got != e.Title {
		t.Errorf("empty workspace changed the title: %q", got)
	}
}

func TestClickableNotification(t *testing.T) {
	clicked := make(chan Event, 1)
	reply := make(chan string, 1)
	var argv []string
	s := Sender{
		OnClick: func(e Event) { clicked <- e },
		actions: func() bool { return true },
		run: func(a []string) (string, error) {
			argv = a
			return <-reply, nil // notify-send waits until the user acts
		},
	}
	e := Event{SessionID: "s1", Title: "(2) acme-api: finished", Body: "b"}
	done := make(chan error, 1)
	go func() { done <- s.Send(e) }()
	if err := <-done; err != nil {
		t.Fatal(err) // returned before the click
	}
	reply <- "default\n"
	if got := <-clicked; got.SessionID != "s1" {
		t.Errorf("clicked event = %+v", got)
	}
	want := []string{"notify-send", "--app-name=claudio", "--urgency=normal", "--action=default=Go to session", "--", "(2) acme-api: finished", "b"}
	if !reflect.DeepEqual(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}

	// Dismissed: notify-send prints nothing, no click.
	s.OnClick = func(Event) { t.Error("dismissed notification counted as a click") }
	finished := make(chan struct{})
	s.run = func([]string) (string, error) { defer close(finished); return "", nil }
	_ = s.Send(e)
	<-finished
}

func TestNotClickable(t *testing.T) {
	onClick := func(Event) {}
	cases := map[string]Sender{
		"no handler":      {actions: func() bool { return true }},
		"custom command":  {Command: []string{"my-notifier"}, OnClick: onClick, actions: func() bool { return true }},
		"old notify-send": {OnClick: onClick, actions: func() bool { return false }},
	}
	for name, s := range cases {
		for _, a := range s.Argv(Event{Title: "t"}) {
			if strings.HasPrefix(a, "--action") {
				t.Errorf("%s: argv has %q", name, a)
			}
		}
	}
}
