// Package tree builds the rows of the home screen: the starred sessions on
// top, then clients, their projects and each project's boards and
// sessions, and the sessions left out in a history at the bottom. It only
// decides what is listed, in which order and what is folded; drawing is
// the TUI's job.
package tree

import (
	"sort"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/domain"
)

// Kind is what a row stands for.
type Kind int

const (
	Section Kind = iota // the starred sessions, or the history
	Client              // a client: the folder below a client root
	Project             // a project: a folder with sessions
	Board               // a board that holds sessions of the project
	Session             // a session; two lines on screen
)

// Section keys.
const (
	PinnedKey  = "sec:pinned"
	HistoryKey = "sec:history"
)

// Ranks order sessions by how much they need the user. A client or a
// project takes the most urgent rank among the sessions below it.
const (
	RankWaiting = iota
	RankWorking
	RankDone
	RankOpen
	RankClosed
)

// RankOf is the rank of a session.
func RankOf(s domain.SessionSummary) int {
	switch s.Status {
	case domain.StatusWaiting:
		return RankWaiting
	case domain.StatusWorking:
		return RankWorking
	case domain.StatusDone:
		return RankDone
	}
	if activity.Open(s) {
		return RankOpen
	}
	return RankClosed
}

// MaxStars is how many starred sessions get a number key (1..9).
const MaxStars = activity.MaxStars

// Row is one row of the tree.
type Row struct {
	Kind Kind
	// Key identifies the row across refreshes. A session listed twice
	// (starred and in its project) has a different key in each place.
	Key    string
	Parent string // key of the row it hangs from; "" at the top
	Depth  int

	Expandable bool
	Expanded   bool

	Title string // Section: "PINNED" or "History"; Client: its name

	Path    string        // Project, Board, Session: the project's folder
	Group   *domain.Group // Project: its sessions; nil for a project known only from a board
	Session *domain.SessionSummary
	Board   *activity.Board
	Star    int // Session: number key of a starred session, 1..MaxStars; 0 for none

	// Client, Project and Section rows: how many sessions they hold and
	// how many are open, the latest activity and the most urgent rank.
	Sessions, Open int
	Last           time.Time
	Rank           int
}

// Options are the inputs besides the loaded projects.
type Options struct {
	Now time.Time
	// All lists every session under its project; otherwise only open
	// and recent ones are, and the rest go to the history.
	All bool
	// ClosedFor keeps a closed session in its project this long after
	// its last message; 0 keeps none.
	ClosedFor time.Duration
	// OpenIdle moves an open session to the history after this long
	// without a message; 0 keeps them all.
	OpenIdle time.Duration
	// HideStarred lists in PINNED only the starred sessions that are
	// open or recent.
	HideStarred bool
	// Starred are the starred session ids, in the order they were
	// starred: the first nine get the number keys.
	Starred []string
	Boards  []activity.Board
	// ClientOf is the client of a project folder, "" when the folder is
	// below no client root: such a project is a row of its own at the
	// top. Nil puts every project at the top.
	ClientOf func(path string) string
	// NameOf is the name a project is listed with; the filter matches
	// it. Nil uses the folder.
	NameOf func(path string) string
	// Expanded holds what the user folded or unfolded, by row key. A row
	// without an entry takes its default.
	Expanded map[string]bool
	// Filter lists only the sessions whose client, project, tickets or
	// title contain it, case ignored, with everything unfolded.
	Filter string
}

func (o Options) recent(s domain.SessionSummary) bool {
	idle := o.Now.Sub(s.LastActivity)
	if activity.Open(s) {
		return o.OpenIdle <= 0 || idle <= o.OpenIdle
	}
	return o.ClosedFor > 0 && idle <= o.ClosedFor
}

func (o Options) clientOf(path string) string {
	if o.ClientOf == nil {
		return ""
	}
	return o.ClientOf(path)
}

func (o Options) nameOf(path string) string {
	if o.NameOf == nil {
		return path
	}
	return o.NameOf(path)
}

func (o Options) matches(s domain.SessionSummary, path string) bool {
	q := strings.ToLower(strings.TrimSpace(o.Filter))
	title := s.CustomTitle
	if title == "" {
		title = s.Title
	}
	for _, field := range []string{title, strings.Join(s.Tickets, " "), o.nameOf(path), o.clientOf(path)} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func (o Options) expanded(key string, def bool) bool {
	if o.Filter != "" {
		return true
	}
	if v, ok := o.Expanded[key]; ok {
		return v
	}
	return def
}

// project is a project of one part of the tree (the main part or the
// history) with what it lists.
type project struct {
	path     string
	group    *domain.Group
	sessions []*domain.SessionSummary
	boards   []*activity.Board
	rank     int
	last     time.Time
}

type client struct {
	name     string
	projects []*project
	rank     int
	last     time.Time
}

// node is a top-level entry: a client, or a project outside every client.
type node struct {
	client  *client
	project *project
}

func (n node) rank() int {
	if n.client != nil {
		return n.client.rank
	}
	return n.project.rank
}

func (n node) last() time.Time {
	if n.client != nil {
		return n.client.last
	}
	return n.project.last
}

// Build returns the rows on screen, top to bottom: folded rows hide their
// children. Clients, projects and sessions are ordered by rank, then by
// latest activity; a project's boards come before its sessions.
func Build(groups []domain.Group, o Options) []Row {
	filtering := strings.TrimSpace(o.Filter) != ""
	stars := starNumbers(groups, o.Starred)

	var main, history []*project
	index := map[string]*project{}
	for gi := range groups {
		g := &groups[gi]
		var shown, left []*domain.SessionSummary
		for si := range g.Sessions {
			s := &g.Sessions[si]
			switch {
			case filtering:
				if o.matches(*s, g.Path) {
					shown = append(shown, s)
				}
			case o.All || o.recent(*s):
				shown = append(shown, s)
			default:
				left = append(left, s)
			}
		}
		if len(shown) > 0 || o.All && !filtering {
			p := &project{path: g.Path, group: g, sessions: shown}
			main = append(main, p)
			index[g.Path] = p
		}
		if len(left) > 0 {
			history = append(history, &project{path: g.Path, group: g, sessions: left})
		}
	}

	boards := append([]activity.Board(nil), o.Boards...)
	sort.SliceStable(boards, func(i, j int) bool { return boards[i].SavedAt.After(boards[j].SavedAt) })
	for bi := range boards {
		b := &boards[bi]
		if filtering && !strings.Contains(strings.ToLower(b.Name+" "+b.Note), strings.ToLower(strings.TrimSpace(o.Filter))) {
			continue
		}
		seen := map[string]bool{}
		for _, path := range b.Projects {
			if seen[path] {
				continue
			}
			seen[path] = true
			p := index[path]
			if p == nil {
				p = &project{path: path, group: findGroup(groups, path)}
				main = append(main, p)
				index[path] = p
			}
			p.boards = append(p.boards, b)
		}
	}

	var rows []Row
	if !filtering {
		rows = appendPinned(rows, groups, o, stars)
	}
	rows = appendPart(rows, main, o, stars, "", 0, !o.All)
	if !filtering && !o.All && len(history) > 0 {
		n := 0
		var last time.Time
		for _, p := range history {
			n += len(p.sessions)
			for _, s := range p.sessions {
				if s.LastActivity.After(last) {
					last = s.LastActivity
				}
			}
		}
		open := o.expanded(HistoryKey, false)
		rows = append(rows, Row{Kind: Section, Key: HistoryKey, Title: "History", Expandable: true, Expanded: open,
			Sessions: n, Last: last, Rank: RankClosed})
		if open {
			rows = appendPart(rows, history, o, stars, "h:", 1, false)
		}
	}
	return rows
}

// starNumbers gives the first MaxStars starred sessions that still exist
// their number key, in the order they were starred.
func starNumbers(groups []domain.Group, starred []string) map[string]int {
	exists := map[string]bool{}
	for _, g := range groups {
		for _, s := range g.Sessions {
			exists[s.ID] = true
		}
	}
	out := map[string]int{}
	for _, id := range starred {
		if exists[id] && len(out) < MaxStars {
			if _, dup := out[id]; !dup {
				out[id] = len(out) + 1
			}
		}
	}
	return out
}

// appendPinned adds the PINNED section: the starred sessions, in the order
// they were starred.
func appendPinned(rows []Row, groups []domain.Group, o Options, stars map[string]int) []Row {
	type pinned struct {
		s     *domain.SessionSummary
		group *domain.Group
	}
	byID := map[string]pinned{}
	for gi := range groups {
		for si := range groups[gi].Sessions {
			s := &groups[gi].Sessions[si]
			byID[s.ID] = pinned{s, &groups[gi]}
		}
	}
	var list []pinned
	seen := map[string]bool{}
	for _, id := range o.Starred {
		p, ok := byID[id]
		if !ok || seen[id] || o.HideStarred && !o.All && !o.recent(*p.s) {
			continue
		}
		seen[id] = true
		list = append(list, p)
	}
	if len(list) == 0 {
		return rows
	}
	open := o.expanded(PinnedKey, true)
	sec := Row{Kind: Section, Key: PinnedKey, Title: "PINNED", Expandable: true, Expanded: open, Sessions: len(list), Rank: RankClosed}
	for _, p := range list {
		sec.Rank = min(sec.Rank, RankOf(*p.s))
		if activity.Open(*p.s) {
			sec.Open++
		}
		if p.s.LastActivity.After(sec.Last) {
			sec.Last = p.s.LastActivity
		}
	}
	rows = append(rows, sec)
	if !open {
		return rows
	}
	for _, p := range list {
		rows = append(rows, Row{Kind: Session, Key: "pin:" + p.s.ID, Parent: PinnedKey, Depth: 1,
			Path: p.group.Path, Group: p.group, Session: p.s, Star: stars[p.s.ID], Rank: RankOf(*p.s)})
	}
	return rows
}

// appendPart adds the clients and projects of one part of the tree: the
// main part (prefix "") or the history ("h:"), below the row parent.
func appendPart(rows []Row, projects []*project, o Options, stars map[string]int, prefix string, depth int, expandProjects bool) []Row {
	parent := ""
	if prefix != "" {
		parent = HistoryKey
	}
	clients := map[string]*client{}
	var nodes []node
	for _, p := range projects {
		sortSessions(p.sessions)
		p.rank, p.last = RankClosed, time.Time{}
		for _, s := range p.sessions {
			p.rank = min(p.rank, RankOf(*s))
			if s.LastActivity.After(p.last) {
				p.last = s.LastActivity
			}
		}
		// A board is saved again every few minutes while it is open: its
		// time says nothing of the work, so it dates only a project known
		// from the board alone.
		switch {
		case len(p.sessions) > 0:
		case p.group != nil:
			p.last = p.group.LastActivity
		default:
			for _, b := range p.boards {
				if b.SavedAt.After(p.last) {
					p.last = b.SavedAt
				}
			}
		}
		name := o.clientOf(p.path)
		if name == "" {
			nodes = append(nodes, node{project: p})
			continue
		}
		c := clients[name]
		if c == nil {
			c = &client{name: name, rank: RankClosed}
			clients[name] = c
			nodes = append(nodes, node{client: c})
		}
		c.projects = append(c.projects, p)
		c.rank = min(c.rank, p.rank)
		if p.last.After(c.last) {
			c.last = p.last
		}
	}
	for _, c := range clients {
		sortProjects(c.projects)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].rank() != nodes[j].rank() {
			return nodes[i].rank() < nodes[j].rank()
		}
		if !nodes[i].last().Equal(nodes[j].last()) {
			return nodes[i].last().After(nodes[j].last())
		}
		return nodeName(nodes[i]) < nodeName(nodes[j])
	})

	for _, n := range nodes {
		if n.project != nil {
			rows = appendProject(rows, n.project, o, stars, prefix, parent, depth, expandProjects)
			continue
		}
		c := n.client
		key := prefix + "c:" + c.name
		open := o.expanded(key, true)
		row := Row{Kind: Client, Key: key, Parent: parent, Depth: depth, Title: c.name, Expandable: true, Expanded: open,
			Last: c.last, Rank: c.rank}
		for _, p := range c.projects {
			if p.group != nil {
				row.Sessions += len(p.group.Sessions)
				row.Open += openCount(p.group)
			}
		}
		rows = append(rows, row)
		if !open {
			continue
		}
		for _, p := range c.projects {
			rows = appendProject(rows, p, o, stars, prefix, key, depth+1, expandProjects)
		}
	}
	return rows
}

func appendProject(rows []Row, p *project, o Options, stars map[string]int, prefix, parent string, depth int, expandProject bool) []Row {
	key := prefix + "p:" + p.path
	def := expandProject || p.rank <= RankOpen
	open := o.expanded(key, def) && (len(p.sessions) > 0 || len(p.boards) > 0)
	row := Row{Kind: Project, Key: key, Parent: parent, Depth: depth, Path: p.path, Group: p.group,
		Expandable: len(p.sessions) > 0 || len(p.boards) > 0, Expanded: open, Last: p.last, Rank: p.rank}
	if p.group != nil {
		row.Sessions = len(p.group.Sessions)
		row.Open = openCount(p.group)
	}
	rows = append(rows, row)
	if !open {
		return rows
	}
	for _, b := range p.boards {
		bk := b.ID
		if bk == "" {
			bk = b.Name
		}
		rows = append(rows, Row{Kind: Board, Key: prefix + "b:" + bk + "@" + p.path, Parent: key, Depth: depth + 1,
			Path: p.path, Group: p.group, Board: b, Rank: RankClosed})
	}
	for _, s := range p.sessions {
		rows = append(rows, Row{Kind: Session, Key: prefix + "s:" + s.ID, Parent: key, Depth: depth + 1,
			Path: p.path, Group: p.group, Session: s, Star: stars[s.ID], Rank: RankOf(*s)})
	}
	return rows
}

func sortSessions(ss []*domain.SessionSummary) {
	sort.SliceStable(ss, func(i, j int) bool {
		ri, rj := RankOf(*ss[i]), RankOf(*ss[j])
		if ri != rj {
			return ri < rj
		}
		return ss[i].LastActivity.After(ss[j].LastActivity)
	})
}

func sortProjects(ps []*project) {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].rank != ps[j].rank {
			return ps[i].rank < ps[j].rank
		}
		if !ps[i].last.Equal(ps[j].last) {
			return ps[i].last.After(ps[j].last)
		}
		return ps[i].path < ps[j].path
	})
}

func nodeName(n node) string {
	if n.client != nil {
		return n.client.name
	}
	return n.project.path
}

// openCount is how many sessions of a project have a running claude.
func openCount(g *domain.Group) int {
	n := 0
	for _, s := range g.Sessions {
		if activity.Open(s) {
			n++
		}
	}
	return n
}

func findGroup(groups []domain.Group, path string) *domain.Group {
	for i := range groups {
		if groups[i].Path == path {
			return &groups[i]
		}
	}
	return nil
}

// Index returns the position of the row with key, or -1.
func Index(rows []Row, key string) int {
	if key == "" {
		return -1
	}
	for i, r := range rows {
		if r.Key == key {
			return i
		}
	}
	return -1
}
