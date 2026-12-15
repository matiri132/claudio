// Package activity selects what the activity panel of the home screen
// shows: the sessions that are open, starred or used in the last days, and
// the boards saved in that time, grouped by project. It only decides what
// goes in and in which order; drawing is the TUI's job.
package activity

import (
	"sort"
	"time"

	"github.com/matiri132/claudio/internal/domain"
)

// DefaultDays is how far back the panel looks when the config says nothing.
const DefaultDays = 3

// MaxStars is how many starred sessions get a number key (1..9).
const MaxStars = 9

// Board is a saved board as the panel lists it. The boards feature fills
// it; this package only needs to know where it belongs and how recent it is.
type Board struct {
	Name     string
	Projects []string // folders of the projects its sessions belong to
	Sessions int
	SavedAt  time.Time
	State    string    // "open", "suspended", "closed", or "" when the feature has none
	Since    time.Time // when it entered State; shown instead of SavedAt when not open
	// Workspaces hold its windows, as the window manager names them
	// ("3: api"); the minimized board shows their numbers.
	Workspaces []string
	Note       string // where it is, in a few words ("ws 3 · 2 sessions"); "" for the count
}

// Entry is one card of the panel: a session or a board.
type Entry struct {
	Session *domain.SessionSummary // nil for a board
	Board   *Board                 // nil for a session
	Starred bool
	Star    int // number key of a starred session, 1..MaxStars; 0 for none
}

// Key identifies an entry across refreshes, so the selection survives them.
// A board can appear under several projects; the key tells those apart.
func (e Entry) Key(project string) string {
	if e.Session != nil {
		return "s:" + e.Session.ID
	}
	return "b:" + e.Board.Name + "@" + project
}

// Project is a project of the panel and its cards: sessions first, then
// boards.
type Project struct {
	Path    string
	Entries []Entry
	Last    time.Time // latest activity of its sessions or save of its boards
	Open    bool      // at least one of its sessions is running
}

// Options are the inputs besides the loaded projects.
type Options struct {
	Now     time.Time
	Days    int             // sessions used within this many days; 0 or less: none by age
	Starred map[string]bool // starred session ids
	Boards  []Board
}

// Open reports whether a session has a running claude.
func Open(s domain.SessionSummary) bool {
	return s.Live || s.Status != ""
}

// Build returns the projects of the panel, in display order: projects with
// an open session first, then by latest activity. Within a project, open
// sessions come first, then by latest activity; boards follow, newest
// first. Starred sessions are always shown; the first MaxStars in display
// order get a number key.
func Build(groups []domain.Group, o Options) []Project {
	cutoff := time.Time{}
	if o.Days > 0 {
		cutoff = o.Now.Add(-time.Duration(o.Days) * 24 * time.Hour)
	}
	recent := func(t time.Time) bool { return !cutoff.IsZero() && !t.Before(cutoff) }

	var out []Project
	index := map[string]int{}
	for gi := range groups {
		g := &groups[gi]
		p := Project{Path: g.Path}
		for si := range g.Sessions {
			s := &g.Sessions[si]
			starred := o.Starred[s.ID]
			if !Open(*s) && !starred && !recent(s.LastActivity) {
				continue
			}
			p.Entries = append(p.Entries, Entry{Session: s, Starred: starred})
			if s.LastActivity.After(p.Last) {
				p.Last = s.LastActivity
			}
			if Open(*s) {
				p.Open = true
			}
		}
		if len(p.Entries) == 0 {
			continue
		}
		sort.SliceStable(p.Entries, func(i, j int) bool {
			a, b := p.Entries[i].Session, p.Entries[j].Session
			if Open(*a) != Open(*b) {
				return Open(*a)
			}
			return a.LastActivity.After(b.LastActivity)
		})
		index[p.Path] = len(out)
		out = append(out, p)
	}

	boards := append([]Board(nil), o.Boards...)
	sort.SliceStable(boards, func(i, j int) bool { return boards[i].SavedAt.After(boards[j].SavedAt) })
	for bi := range boards {
		b := &boards[bi]
		if !recent(b.SavedAt) {
			continue
		}
		seen := map[string]bool{}
		for _, path := range b.Projects {
			if seen[path] {
				continue
			}
			seen[path] = true
			i, ok := index[path]
			if !ok {
				i = len(out)
				index[path] = i
				out = append(out, Project{Path: path})
			}
			out[i].Entries = append(out[i].Entries, Entry{Board: b})
			if b.SavedAt.After(out[i].Last) {
				out[i].Last = b.SavedAt
			}
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Open != out[j].Open {
			return out[i].Open
		}
		return out[i].Last.After(out[j].Last)
	})

	star := 0
	for pi := range out {
		for ei := range out[pi].Entries {
			e := &out[pi].Entries[ei]
			if e.Starred && star < MaxStars {
				star++
				e.Star = star
			}
		}
	}
	return out
}

// Counts are the totals the panel shows in its title row.
type Counts struct {
	Waiting, Working, Done, Open, Sessions, Boards int
}

// Count adds up the cards of the panel.
func Count(projects []Project) Counts {
	var c Counts
	boards := map[string]bool{} // a board shows under each of its projects
	for _, p := range projects {
		for _, e := range p.Entries {
			if e.Board != nil {
				if !boards[e.Board.Name] {
					boards[e.Board.Name] = true
					c.Boards++
				}
				continue
			}
			c.Sessions++
			switch e.Session.Status {
			case domain.StatusWaiting:
				c.Waiting++
			case domain.StatusWorking:
				c.Working++
			case domain.StatusDone:
				c.Done++
			}
			if Open(*e.Session) {
				c.Open++
			}
		}
	}
	return c
}
