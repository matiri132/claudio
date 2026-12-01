// Package notify tells the user, through the desktop notification service,
// that a session needs attention: it started waiting for an answer, or it
// finished its turn. It decides which status changes deserve a
// notification and sends them; it knows nothing about how status is
// collected.
package notify

import (
	"fmt"
	"os/exec"
	"sync"

	"github.com/matiri132/claudio/internal/domain"
)

// Event is one notification to show.
type Event struct {
	SessionID string
	Title     string // notification title
	Body      string // notification body
	Urgent    bool   // waiting for the user, as opposed to merely finished
}

// SessionState is what the tracker needs to know about a session.
type SessionState struct {
	ID      string
	Status  string // one of domain.Status*, or ""
	Title   string // session title, for the notification body
	Project string // project name, for the notification title
}

// Tracker remembers the status of each session between refreshes and
// reports the transitions worth a notification.
type Tracker struct {
	mu     sync.Mutex
	primed bool
	last   map[string]string
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker { return &Tracker{last: map[string]string{}} }

// Observe takes the current state of every session and returns the events
// for those that just started waiting or just finished.
//
// The first call never returns events: it only records where things stand,
// so starting claudio does not replay a notification for every session
// that was already waiting. A session seen for the first time later on is
// treated the same way, unless it is already waiting: a brand-new session
// asking for a permission is exactly what the user wants to hear about.
func (t *Tracker) Observe(sessions []SessionState) []Event {
	t.mu.Lock()
	defer t.mu.Unlock()

	var events []Event
	seen := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		seen[s.ID] = true
		prev, known := t.last[s.ID]
		t.last[s.ID] = s.Status
		if !t.primed || prev == s.Status {
			continue
		}
		switch s.Status {
		case domain.StatusWaiting:
			events = append(events, Event{
				SessionID: s.ID,
				Title:     label(s.Project, "needs your answer"),
				Body:      s.Title,
				Urgent:    true,
			})
		case domain.StatusDone:
			// "done" is only news after work the user saw start.
			if known && (prev == domain.StatusWorking || prev == domain.StatusWaiting) {
				events = append(events, Event{
					SessionID: s.ID,
					Title:     label(s.Project, "finished"),
					Body:      s.Title,
				})
			}
		}
	}
	for id := range t.last {
		if !seen[id] {
			delete(t.last, id)
		}
	}
	t.primed = true
	return events
}

func label(project, what string) string {
	if project == "" {
		return "Claude " + what
	}
	return project + ": " + what
}

// Sender delivers events.
type Sender struct {
	// Command overrides notify-send. It runs without a shell; the title
	// and the body are appended as the last two arguments.
	Command []string
	// run starts the process. Replaced in tests.
	run func(argv []string) error
}

// Argv returns the command line for an event. Title and body are separate
// arguments, never interpolated into a shell string: a session title is
// arbitrary text written by a model.
func (s Sender) Argv(e Event) []string {
	if len(s.Command) > 0 {
		return append(append([]string{}, s.Command...), e.Title, e.Body)
	}
	urgency := "normal"
	if e.Urgent {
		urgency = "critical"
	}
	// "--" ends option parsing so a title that starts with "-" is text.
	return []string{"notify-send", "--app-name=claudio", "--urgency=" + urgency, "--", e.Title, e.Body}
}

// Send shows the notification. It returns an error when the notifier is
// not installed or fails; callers decide whether to surface it.
func (s Sender) Send(e Event) error {
	argv := s.Argv(e)
	run := s.run
	if run == nil {
		run = func(argv []string) error {
			if _, err := exec.LookPath(argv[0]); err != nil {
				return fmt.Errorf("%s not found in PATH", argv[0])
			}
			return exec.Command(argv[0], argv[1:]...).Run()
		}
	}
	return run(argv)
}
