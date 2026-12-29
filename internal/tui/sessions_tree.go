package tui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tree"
	"github.com/matiri132/claudio/internal/tui/theme"
)

// The home screen is one tree: the starred sessions on top, then the
// clients, their projects and each project's boards and sessions, and the
// sessions left out in a history at the bottom (internal/tree decides
// which). Enter focuses the window of an open session, resumes a closed
// one, resumes or focuses a board, and folds or unfolds any other row.

// ----- boards -----

// BoardHooks connect the tree to the boards feature.
type BoardHooks struct {
	// List returns every board, and the tree shows them all: the feature
	// forgets the old ones. It runs on every refresh, whenever a feature
	// returns PanelsChangedMsg and after every ResultMsg, so it must only
	// read state kept in memory.
	List func() ([]activity.Board, error)
	// Open runs on Enter on a board row: it resumes the board, or focuses
	// it when every session is open.
	Open func(a *App, b activity.Board) tea.Cmd
	// ToggleSaved runs on w: it saves the board, or lets a saved one go
	// back to auto.
	ToggleSaved func(a *App, b activity.Board) tea.Cmd
	// Suspend runs on S: it asks, then closes the board's windows and
	// keeps it to resume later.
	Suspend func(a *App, b activity.Board) tea.Cmd
	// Delete runs on D: it asks, then closes the board's windows and
	// forgets it.
	Delete func(a *App, b activity.Board) tea.Cmd
}

var boardHooks BoardHooks

// RegisterBoards connects the tree to the boards. Without a registration
// the tree lists sessions only.
func RegisterBoards(h BoardHooks) { boardHooks = h }

// listBoards lists the boards, or none when no feature provides them.
func listBoards() ([]activity.Board, error) {
	if boardHooks.List == nil {
		return nil, nil
	}
	return boardHooks.List()
}

// BoardMsg asks the boards feature to act on a board: "open", "save",
// "suspend" or "delete". The view cannot reach the App, so it returns this
// message and the App dispatches it.
type BoardMsg struct {
	Board  activity.Board
	Action string
}

// ----- state -----

// refreshTree rebuilds the rows from the loaded sessions, stars, boards,
// folds and filter. Called after every load and every change of them.
func (v *SessionsView) refreshTree() {
	var starred []string
	if v.meta != nil {
		starred = v.meta.StarredIDs()
	}
	v.treeRows = tree.Build(v.groups, tree.Options{
		Now:         timeNow(),
		All:         v.showAll,
		ClosedFor:   v.closedFor,
		OpenIdle:    v.openIdle,
		HideStarred: v.hideStarred,
		Starred:     starred,
		Boards:      v.boards,
		ClientOf:    v.clientOf,
		NameOf:      v.projectName,
		Expanded:    v.treeFolds,
		Filter:      v.filterText,
	})
	// Keep the cursor on the same row; when it left the tree, stay at the
	// same position.
	if i := tree.Index(v.treeRows, v.treeSel); i >= 0 {
		v.treeIdx = i
	} else if n := len(v.treeRows); n > 0 {
		v.treeIdx = min(max(v.treeIdx, 0), n-1)
		v.treeSel = v.treeRows[v.treeIdx].Key
	} else {
		v.treeIdx, v.treeSel = 0, ""
	}
}

// clientOf is the client of a project folder, "" outside every client
// root.
func (v *SessionsView) clientOf(path string) string {
	return clients.Name(v.cfg.Clients, path, "")
}

// projectName is the name a project is listed with.
func (v *SessionsView) projectName(path string) string {
	name := pathutil.FriendlyName(path)
	if v.meta != nil {
		name = v.meta.DisplayName(path, name)
	}
	return name
}

// projectNameColor is the name and colour a project is listed with.
func (v *SessionsView) projectNameColor(path string) (string, string) {
	name := v.projectName(path)
	return name, v.colorOf(path, name).Background
}

// clientColor is the colour of a client: chosen for it, or its palette
// colour, never a project's own.
func (v *SessionsView) clientColor(name, dir string) string {
	chosen := clients.Chosen{}
	if v.meta != nil {
		chosen.Clients = v.meta.ClientColors()
	}
	return clients.Resolve(v.cfg.Clients, chosen, dir, name).Background
}

// treeCursor is the row under the cursor on the home screen, or nil.
func (v *SessionsView) treeCursor() *tree.Row {
	if v.mode != modeGroups || v.treeIdx < 0 || v.treeIdx >= len(v.treeRows) {
		return nil
	}
	return &v.treeRows[v.treeIdx]
}

// CursorSession is the session a command acts on: the one under the
// cursor of the tree or of a project's table, or the one described.
func (v *SessionsView) CursorSession() *domain.SessionSummary {
	switch v.mode {
	case modeGroups:
		if r := v.treeCursor(); r != nil {
			return r.Session
		}
	case modeDetail:
		return v.tableSession()
	case modeDescribeSession:
		return v.describedSession
	}
	return nil
}

// CursorGroup is the project a command acts on: the project under the
// cursor, the project of the board or session under it, or the project
// whose sessions are listed.
func (v *SessionsView) CursorGroup() *domain.Group {
	switch v.mode {
	case modeGroups:
		if r := v.treeCursor(); r != nil {
			return r.Group
		}
	case modeProjects:
		return v.tableGroup()
	case modeDetail:
		return v.selected
	case modeDescribeGroup:
		return v.describedGroup
	}
	return nil
}

// cursorPath is the folder of the project under the cursor, or of the
// project of the board or session under it; "" elsewhere.
func (v *SessionsView) cursorPath() string {
	if r := v.treeCursor(); r != nil {
		return r.Path
	}
	if g := v.CursorGroup(); g != nil && v.mode != modeDescribeGroup {
		return g.Path
	}
	return ""
}

// cursorBoard is the board under the cursor, or nil.
func (v *SessionsView) cursorBoard() *activity.Board {
	if r := v.treeCursor(); r != nil {
		return r.Board
	}
	return nil
}

// starredSession returns the starred session with number key n (1..9).
func (v *SessionsView) starredSession(n int) *domain.SessionSummary {
	for _, r := range v.treeRows {
		if r.Session != nil && r.Star == n {
			return r.Session
		}
	}
	// A folded row hides its starred sessions: look them up anyway.
	if v.meta == nil {
		return nil
	}
	k := 0
	for _, id := range v.meta.StarredIDs() {
		if s := v.sessionByID(id); s != nil {
			if k++; k == n {
				return s
			}
		}
	}
	return nil
}

// starredCount is how many starred sessions exist.
func (v *SessionsView) starredCount() int {
	if v.meta == nil {
		return 0
	}
	n := 0
	for _, id := range v.meta.StarredIDs() {
		if v.sessionByID(id) != nil {
			n++
		}
	}
	return n
}

// anyBoard reports whether the tree lists a board.
func (v *SessionsView) anyBoard() bool { return len(v.boards) > 0 }

// sessionByID finds a loaded session.
func (v *SessionsView) sessionByID(id string) *domain.SessionSummary {
	for gi := range v.groups {
		if s := findSession(v.groups[gi].Sessions, id); s != nil {
			return s
		}
	}
	return nil
}

// ----- keys -----

// handleTreeKey handles a key on the home screen. Keys it does not claim
// (refresh, help, star numbers, commands) fall through.
func (v *SessionsView) handleTreeKey(k tea.KeyMsg) (tea.Cmd, bool) {
	if v.filtering {
		return v.handleFilterKey(k), true
	}
	r := v.treeCursor()
	switch k.String() {
	case "j", "down":
		v.moveTree(1)
	case "k", "up":
		v.moveTree(-1)
	case "g", "home":
		v.moveTree(-len(v.treeRows))
	case "G", "end":
		v.moveTree(len(v.treeRows))
	case "ctrl+d", "pgdown":
		v.moveTree(max(v.treeHeight()/4, 1))
	case "ctrl+u", "pgup":
		v.moveTree(-max(v.treeHeight()/4, 1))
	case "l", "right":
		if r != nil && r.Expandable && !r.Expanded {
			v.setFold(r.Key, true)
		} else if r != nil && r.Expanded {
			v.moveTree(1)
		}
	case "h", "left":
		if r != nil && r.Expandable && r.Expanded {
			v.setFold(r.Key, false)
		} else if r != nil && r.Parent != "" {
			if i := tree.Index(v.treeRows, r.Parent); i >= 0 {
				v.treeIdx, v.treeSel = i, r.Parent
			}
		}
	case "enter":
		return v.openTreeRow(), true
	case "/":
		v.filtering = true
		v.filter = lineField()
		v.filter.Placeholder = "client, project, ticket or title"
		v.filter.SetValue(v.filterText)
		v.filter.CursorEnd()
		return v.filter.Focus(), true
	case "esc":
		if v.filterText != "" {
			v.setFilter("")
		}
	case "d":
		v.handleDescribe()
	case "s":
		return v.toggleStarOnCursor(), true
	case "M":
		return v.messageTarget(), true
	case "w", "S", "D":
		return v.boardOrSessionKey(k.String()), true
	case "backspace":
	default:
		return nil, false
	}
	return nil, true
}

// boardOrSessionKey is w, S and D: they act on the board under the
// cursor; D also sends a session to the trash.
func (v *SessionsView) boardOrSessionKey(key string) tea.Cmd {
	if b := v.cursorBoard(); b != nil {
		action := map[string]string{"w": "save", "S": "suspend", "D": "delete"}[key]
		bb := *b
		return func() tea.Msg { return BoardMsg{Board: bb, Action: action} }
	}
	if key == "D" && v.CursorSession() != nil {
		if err := v.RequestDelete(); err != nil {
			v.Warn(err.Error())
		}
		return nil
	}
	what := map[string]string{"w": "w saves a board", "S": "S suspends a board", "D": "D deletes a session or a board"}[key]
	v.Info(what + ": move to its row")
	return nil
}

func (v *SessionsView) moveTree(delta int) {
	n := len(v.treeRows)
	if n == 0 {
		return
	}
	v.treeIdx = min(max(v.treeIdx+delta, 0), n-1)
	v.treeSel = v.treeRows[v.treeIdx].Key
}

// setFold unfolds (true) or folds a row and keeps the cursor on it.
func (v *SessionsView) setFold(key string, open bool) {
	if v.treeFolds == nil {
		v.treeFolds = map[string]bool{}
	}
	v.treeFolds[key] = open
	v.treeSel = key
	v.refreshTree()
}

// openTreeRow is Enter: the window of an open session, a new terminal for
// a closed one, the board for a board, and a fold for any other row.
func (v *SessionsView) openTreeRow() tea.Cmd {
	r := v.treeCursor()
	switch {
	case r == nil:
		return nil
	case r.Session != nil:
		return v.openSession(*r.Session)
	case r.Board != nil:
		b := *r.Board
		return func() tea.Msg { return BoardMsg{Board: b, Action: "open"} }
	case r.Expandable:
		v.setFold(r.Key, !r.Expanded)
	}
	return nil
}

// openSession focuses the window of a running session, or resumes a
// closed one in a new terminal. A second claude on the same transcript
// would corrupt it.
func (v *SessionsView) openSession(s domain.SessionSummary) tea.Cmd {
	v.markSeen(s)
	if s.Live {
		return focusSessionCmd(s)
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = s.ProjectDecoded
	}
	v.refreshing = true
	return tea.Batch(resumeCmd(v.cfg, cwd, s.ID, v.windowTitle(s), displayTitle(s)), spinnerTickCmd())
}

// handleFilterKey is a key typed in the filter: the tree follows each
// keystroke. Enter keeps the filter and goes back to the tree; Esc drops
// it.
func (v *SessionsView) handleFilterKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "enter":
		v.filtering = false
		v.filter.Blur()
		return nil
	case "esc":
		v.filtering = false
		v.filter.Blur()
		v.setFilter("")
		return nil
	case "up", "down":
		v.moveTree(map[string]int{"up": -1, "down": 1}[k.String()])
		return nil
	}
	var cmd tea.Cmd
	v.filter, cmd = v.filter.Update(k)
	v.setFilter(v.filter.Value())
	return cmd
}

func (v *SessionsView) setFilter(text string) {
	if strings.TrimSpace(text) == "" {
		text = ""
	}
	if text == v.filterText {
		return
	}
	v.filterText = text
	v.refreshTree()
	if text != "" {
		// Land on the first session that matches.
		for i, r := range v.treeRows {
			if r.Session != nil {
				v.treeIdx, v.treeSel = i, r.Key
				break
			}
		}
	}
}

// ----- unseen -----

// unseen reports whether a session asks for the user and the user has
// not looked at it since: it needs an answer or finished its turn, and
// nobody focused its window from claudio or in the window manager.
func (v *SessionsView) unseen(s domain.SessionSummary) bool {
	if s.Status != domain.StatusWaiting && s.Status != domain.StatusDone {
		return false
	}
	at, ok := v.seen[s.ID]
	return !ok || !at.Equal(s.StatusSince)
}

// markSeen clears the unseen mark of a session until its status changes.
func (v *SessionsView) markSeen(s domain.SessionSummary) {
	if s.Status != domain.StatusWaiting && s.Status != domain.StatusDone {
		return
	}
	if v.seen == nil {
		v.seen = map[string]time.Time{}
	}
	v.seen[s.ID] = s.StatusSince
}

// ----- layout -----

// treeHeight is how many lines the tree has on screen: what the header,
// the box, the toast and the footer leave.
func (v *SessionsView) treeHeight() int {
	return max(v.height-frameChrome-2, 3)
}

// treeInner is the width inside the box's border and padding.
func (v *SessionsView) treeInner() int { return max(v.width-4, 20) }

// rowLines is how many lines a row takes: a session takes two.
func rowLines(r tree.Row) int {
	if r.Kind == tree.Session {
		return 2
	}
	return 1
}

// ----- drawing -----

var (
	treeSelStyle   = lipgloss.NewStyle().Foreground(theme.SelectedFg).Background(theme.SelectedBg).Bold(true)
	treeTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(theme.Accent)
	unseenStyle    = lipgloss.NewStyle().Background(theme.Unseen)
	waitingStyle   = lipgloss.NewStyle().Foreground(theme.NeedsYou).Bold(true)
	workingStyle   = lipgloss.NewStyle().Foreground(theme.Working)
	doneStyle      = lipgloss.NewStyle().Foreground(theme.Done)
	openStyle      = lipgloss.NewStyle().Foreground(theme.Live)
	faintStyle     = lipgloss.NewStyle().Faint(true)
	sectionStyle   = lipgloss.NewStyle().Bold(true).Foreground(theme.Muted)
)

// Glyphs of the tree.
const (
	closedGlyph = "○"
	cardBar     = "▌"
	cursorMark  = "❯"
	foldOpen    = "▾"
	foldShut    = "▸"
	boardMark   = "▣"
	savedGlyph  = "◆"
)

// renderTree draws the box of the home screen, exactly treeHeight()+2
// lines tall and the terminal wide.
func (v *SessionsView) renderTree() string {
	inner := v.treeInner()
	view := v.treeHeight()
	lines, tops := v.treeLines(inner)

	// Scroll so the row under the cursor is on screen.
	if v.treeIdx < len(tops) {
		top := tops[v.treeIdx]
		bottom := top + rowLines(v.treeRows[v.treeIdx]) - 1
		if top < v.treeOffset {
			v.treeOffset = top
		}
		if bottom >= v.treeOffset+view {
			v.treeOffset = bottom - view + 1
		}
	}
	v.treeOffset = min(max(v.treeOffset, 0), max(len(lines)-view, 0))
	shown := lines[v.treeOffset:min(len(lines), v.treeOffset+view)]
	for len(shown) < view {
		shown = append(shown, "")
	}

	mode := "now"
	if v.showAll {
		mode = "all"
	}
	right := faintStyle.Render(mode)
	if len(lines) > view && len(v.treeRows) > 0 {
		right = faintStyle.Render(fmt.Sprintf("↕ %d/%d · ", v.treeIdx+1, len(v.treeRows))) + right
	}
	title := treeTitleStyle.Render("Sessions")
	if v.filterText != "" || v.filtering {
		title += " " + faintStyle.Render("/") + v.filterView()
	}
	return titledBox(title, right, shown, v.width, true)
}

// filterView is the filter as typed, with a cursor while it is being
// typed.
func (v *SessionsView) filterView() string {
	if v.filtering {
		return v.filter.View()
	}
	return v.filterText
}

// titledBox draws lines in a rounded box w cells wide, with title on the
// left of the top border and right on its right.
func titledBox(title, right string, lines []string, w int, focused bool) string {
	border := lipgloss.NewStyle().Foreground(theme.Border)
	if focused {
		border = lipgloss.NewStyle().Foreground(theme.Accent)
	}
	inner := max(w-4, 1)
	title = ansi.Truncate(title, max(inner-ansi.StringWidth(right)-4, 4), "…")
	fill := max(w-8-ansi.StringWidth(title)-ansi.StringWidth(right), 1)
	top := border.Render("╭─ ") + title + " " + border.Render(strings.Repeat("─", fill)) + " " + right + border.Render(" ─╮")
	if right == "" {
		top = border.Render("╭─ ") + title + " " + border.Render(strings.Repeat("─", max(w-5-ansi.StringWidth(title), 1))+"╮")
	}
	out := []string{top}
	for _, l := range lines {
		l = ansi.Truncate(l, inner, "…")
		out = append(out, border.Render("│")+" "+padRight(l, inner)+" "+border.Render("│"))
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", max(w-2, 0))+"╯"))
	return strings.Join(out, "\n")
}

// treeLines draws every row at width inner and returns, for each row,
// the line it starts at.
func (v *SessionsView) treeLines(inner int) (lines []string, tops []int) {
	if len(v.treeRows) == 0 {
		return []string{faintStyle.Render(v.emptyTreeText())}, nil
	}
	tops = make([]int, len(v.treeRows))
	for i, r := range v.treeRows {
		if boardEdge(v.treeRows, i, i-1) {
			lines = append(lines, "")
		}
		tops[i] = len(lines)
		lines = append(lines, v.renderRow(r, inner, i == v.treeIdx && v.mode == modeGroups)...)
		if boardEdge(v.treeRows, i, i+1) {
			lines = append(lines, "")
		}
	}
	return lines, tops
}

// boardEdge reports whether row i is a board and row j, the one above or
// below it, is not: a blank line goes between them, so the boards of a
// project stand apart from the project row and from its sessions. A board
// at the very end of the tree gets one too.
func boardEdge(rows []tree.Row, i, j int) bool {
	if rows[i].Kind != tree.Board {
		return false
	}
	if j < 0 {
		return false
	}
	return j >= len(rows) || rows[j].Kind != tree.Board
}

func (v *SessionsView) emptyTreeText() string {
	if v.filterText != "" {
		return fmt.Sprintf("no session matches %q (Esc clears the filter)", v.filterText)
	}
	if len(v.groups) == 0 {
		return "no Claude session yet: :new starts one"
	}
	msg := "nothing open"
	if v.closedFor > 0 {
		msg += " and nothing used in the last " + spanText(v.closedFor)
	}
	return msg + " (:activity lists every session)"
}

// renderRow draws one row: one line, two for a session.
func (v *SessionsView) renderRow(r tree.Row, w int, selected bool) []string {
	indent := strings.Repeat("  ", r.Depth)
	fold := "  "
	if r.Expandable {
		fold = foldShut + " "
		if r.Expanded {
			fold = foldOpen + " "
		}
	}
	var left, right string
	switch r.Kind {
	case tree.Section:
		if r.Key == tree.PinnedKey {
			left = fold + starGlyphStyle.Render("★") + " " + sectionStyle.Render(r.Title)
			right = faintStyle.Render(strconv.Itoa(r.Sessions))
		} else {
			left = fold + sectionStyle.Render(r.Title) + faintStyle.Render(fmt.Sprintf(" · %d left out", r.Sessions))
			right = faintStyle.Render(ageOrDash(r.Last))
		}
	case tree.Client:
		color := v.clientColor(r.Title, v.firstPathOf(r))
		left = fold + lipgloss.NewStyle().Bold(true).Render(colorName(strings.ToUpper(r.Title), color))
		right = rankGlyph(r.Rank) + " " + countsText(r)
	case tree.Project:
		name, color := v.projectNameColor(r.Path)
		left = fold + lipgloss.NewStyle().Bold(true).Render(colorName(name, color)) +
			"  " + faintStyle.Render(pathutil.Display(r.Path))
		right = rankGlyph(r.Rank) + " " + countsText(r) + "  " + faintStyle.Render(fmt.Sprintf("%4s", ageOrDash(r.Last)))
	case tree.Board:
		left, right = boardRowText(r.Board)
	case tree.Session:
		return v.renderSessionRow(r, indent, w, selected)
	}
	line := spread(indent+left, right, w-1)
	if selected {
		return []string{treeSelStyle.Render(cursorMark + ansi.Strip(line))}
	}
	return []string{" " + line}
}

// firstPathOf is the folder of the first project below a client row, for
// its colour.
func (v *SessionsView) firstPathOf(r tree.Row) string {
	i := tree.Index(v.treeRows, r.Key)
	for j := i + 1; i >= 0 && j < len(v.treeRows) && v.treeRows[j].Depth > r.Depth; j++ {
		if v.treeRows[j].Path != "" {
			return v.treeRows[j].Path
		}
	}
	return r.Title
}

// rankGlyph is the most urgent status below a client or project row, so
// a folded row still says that someone waits.
func rankGlyph(rank int) string {
	switch rank {
	case tree.RankWaiting:
		return waitingStyle.Render(waitingGlyph)
	case tree.RankWorking:
		return workingStyle.Render(workingGlyph)
	case tree.RankDone:
		return doneStyle.Render(doneGlyph)
	case tree.RankOpen:
		return openStyle.Render(liveGlyph)
	}
	return " "
}

// countsText is "2/5": open and total sessions, or the total alone when
// none is open.
func countsText(r tree.Row) string {
	if r.Open > 0 {
		return openStyle.Render(strconv.Itoa(r.Open)) + faintStyle.Render("/"+strconv.Itoa(r.Sessions))
	}
	return faintStyle.Render(strconv.Itoa(r.Sessions))
}

// boardRowText is a board row: its name, state and kind on the left,
// where it is and how many sessions it holds on the right.
func boardRowText(b *activity.Board) (string, string) {
	parts := []string{lipgloss.NewStyle().Bold(true).Render(boardMark + " " + b.Name)}
	if b.State != "" {
		parts = append(parts, boardStateText(b.State))
	}
	parts = append(parts, boardKindText(b))
	note := b.Note
	if note == "" {
		note = plural(b.Sessions, "session", "sessions")
	}
	return strings.Join(parts, faintStyle.Render(" · ")), faintStyle.Render(note)
}

// renderSessionRow draws the two lines of a session: the bar in the
// project's colour, the ticket, the status and the star; then the title,
// the context use, the cost and how long ago it was used.
func (v *SessionsView) renderSessionRow(r tree.Row, indent string, w int, selected bool) []string {
	s := *r.Session
	_, color := v.projectNameColor(r.Path)
	l1 := statusText(s)
	if badge := ticketBadge(s, color); badge != "" {
		l1 = badge + " " + l1
	}
	if r.Depth == 1 && r.Parent == tree.PinnedKey {
		name, _ := v.projectNameColor(r.Path)
		l1 += "  " + faintStyle.Render(name)
	}
	r1 := ""
	if r.Star > 0 {
		r1 = starGlyphStyle.Render("★" + strconv.Itoa(r.Star))
	}
	var meta []string
	if s.ContextPct != nil {
		meta = append(meta, ctxText(*s.ContextPct))
	}
	if s.CostUSD != nil {
		meta = append(meta, faintStyle.Render(costText(*s.CostUSD)))
	}
	meta = append(meta, faintStyle.Render(ageSince(s.LastActivity)))
	l2 := titleCell(s)
	r2 := strings.Join(meta, faintStyle.Render(" · "))

	body := w - 1 - ansi.StringWidth(indent) - 1 // cursor column, indent, bar
	line1 := spread(" "+l1, r1, body)
	line2 := spread(" "+l2, r2, body)
	switch {
	case selected:
		return []string{
			treeSelStyle.Render(cursorMark + indent + cardBar + ansi.Strip(line1)),
			treeSelStyle.Render(" " + indent + cardBar + ansi.Strip(line2)),
		}
	case v.unseen(s):
		line1, line2 = unseenStyle.Render(line1), unseenStyle.Render(line2)
	}
	bar := colorName(cardBar, color)
	return []string{" " + indent + bar + line1, " " + indent + bar + line2}
}

// costText is a cost in dollars: "$3.41", "$0.08", "$112".
func costText(usd float64) string {
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// padRight pads s with spaces to w cells.
func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// ageSince is how long ago t was, never negative: a clock that moved back
// shows "0s", not "-3s".
func ageSince(t time.Time) string {
	return humanAge(max(timeNow().Sub(t), 0))
}

// boardKindText says whether the user saved the board.
func boardKindText(b *activity.Board) string {
	if b.Saved {
		return lipgloss.NewStyle().Bold(true).Render(savedGlyph + " saved")
	}
	return faintStyle.Render("auto")
}

// boardStateText colours the state of a board like the state of a
// session: open in green, suspended in orange, the rest faint.
func boardStateText(state string) string {
	switch state {
	case "open":
		return openStyle.Render(state)
	case "suspended":
		return waitingStyle.Render(state)
	}
	return faintStyle.Render(state)
}

// ticketBadge is the main ticket on the project's colour, "" when the
// session has none.
func ticketBadge(s domain.SessionSummary, color string) string {
	t := ticketCell(s)
	if t == "" {
		return ""
	}
	if color == "" {
		return t
	}
	c := lipgloss.Color(color)
	return lipgloss.NewStyle().Background(c).Foreground(lipgloss.Color(clients.TextOn(color))).Render(" " + t + " ")
}

// statusText is the status glyph and words of a session, with how long it
// has been in that status.
func statusText(s domain.SessionSummary) string {
	since := ""
	if !s.StatusSince.IsZero() {
		since = " " + ageSince(s.StatusSince)
	}
	switch s.Status {
	case domain.StatusWaiting:
		return waitingStyle.Render(waitingGlyph + " needs you" + since)
	case domain.StatusWorking:
		return workingStyle.Render(workingGlyph + " working" + since)
	case domain.StatusDone:
		return doneStyle.Render(doneGlyph + " done" + since)
	}
	if s.Live {
		return openStyle.Render(liveGlyph + " open")
	}
	return faintStyle.Render(closedGlyph + " closed")
}

// ctxText is the context use, coloured like the rate limits once it gets
// high.
func ctxText(pct float64) string {
	text := fmt.Sprintf("%.0f%%", pct)
	switch {
	case pct >= 80:
		return pctCritStyle.Render(text)
	case pct >= 50:
		return pctWarnStyle.Render(text)
	}
	return faintStyle.Render(text)
}

// spread puts left at the start and right at the end of a w-cell line.
// The right part is dropped when it leaves no room for the left one.
func spread(left, right string, w int) string {
	rw := ansi.StringWidth(right)
	if rw > 0 && rw+8 > w {
		right, rw = "", 0
	}
	lw := w - rw
	if rw > 0 {
		lw--
	}
	left = ansi.Truncate(left, lw, "…")
	pad := max(w-ansi.StringWidth(left)-rw, 0)
	return left + strings.Repeat(" ", pad) + right
}

// ----- command -----

// toggleShowAll switches the tree between the open and recent sessions
// and every session, and remembers the choice.
func (v *SessionsView) toggleShowAll() {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	all, err := v.meta.ToggleShowAll()
	if err != nil {
		v.Error("save failed: " + err.Error())
		return
	}
	v.showAll = all
	v.refreshTree()
	if all {
		v.Info("every session, under its project (:activity lists the open and recent ones)")
	} else {
		v.Info("open and recent sessions; the rest are in History (:activity lists every session)")
	}
}

// setClosedFor changes how long closed sessions stay in their project,
// until claudio exits.
func (v *SessionsView) setClosedFor(d time.Duration) {
	v.closedFor = d
	v.refreshTree()
	what := "no closed sessions"
	if d > 0 {
		what = "closed sessions used in the last " + spanText(d)
	}
	v.Info("now: " + what + " until claudio exits ([activity] closed_idle in config.toml keeps it)")
}

// spanShort is a span the way config.toml writes it: "3d", "12h", "1d12h".
func spanShort(d time.Duration) string {
	var out string
	if days := d / (24 * time.Hour); days > 0 {
		out = strconv.Itoa(int(days)) + "d"
		d -= days * 24 * time.Hour
	}
	if h := d / time.Hour; h > 0 {
		out += strconv.Itoa(int(h)) + "h"
		d -= h * time.Hour
	}
	if m := d / time.Minute; m > 0 {
		out += strconv.Itoa(int(m)) + "m"
		d -= m * time.Minute
	}
	if sec := d / time.Second; sec > 0 {
		out += strconv.Itoa(int(sec)) + "s"
	}
	if out == "" {
		return d.String()
	}
	return out
}

// spanText says a span in words: "3 days", "12 hours", "90 minutes".
func spanText(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return plural(int(d/(24*time.Hour)), "day", "days")
	case d%time.Hour == 0:
		return plural(int(d/time.Hour), "hour", "hours")
	case d%time.Minute == 0:
		return plural(int(d/time.Minute), "minute", "minutes")
	}
	return d.String()
}

// RenameGroup gives a project a display name; "" clears it.
func (v *SessionsView) RenameGroup(path, name string) error {
	if v.meta == nil {
		return nil
	}
	if err := v.meta.SetName(path, name); err != nil {
		return err
	}
	v.refreshTree()
	return nil
}

// clientDir is the folder of a client: the parent of its first project.
func clientDir(r tree.Row, rows []tree.Row) string {
	i := tree.Index(rows, r.Key)
	for j := i + 1; i >= 0 && j < len(rows) && rows[j].Depth > r.Depth; j++ {
		if rows[j].Path != "" {
			return filepath.Dir(rows[j].Path)
		}
	}
	return ""
}

func init() {
	RegisterCommand(Command{
		Names: []string{"activity", "act"},
		Usage: ":activity [time]",
		Help:  "list every session, or only the open and recent ones; with a time (12h, 3d), how long closed sessions stay",
		Run: func(a *App, rest string) tea.Cmd {
			v := a.Sessions()
			rest = strings.TrimSpace(rest)
			if rest == "" {
				v.toggleShowAll()
				return nil
			}
			d, err := config.ParseSpan(rest)
			if err != nil {
				v.Warn(":activity  |  :activity <time: 12h, 3d, 1w; a number is days>   (0: no closed sessions)")
				return nil
			}
			if v.showAll {
				v.toggleShowAll()
			}
			v.setClosedFor(d)
			return nil
		},
	})
}
