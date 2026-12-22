package tui

import (
	"fmt"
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
	"github.com/matiri132/claudio/internal/tui/table"
)

// The activity panel splits the home screen: projects on top, and below
// them the sessions that are open, starred or used in the last days, as
// cards grouped by project, with the boards saved in that time. Tab moves
// the focus between the two; on a card, Enter focuses the window of an
// open session or resumes a closed one.

// ----- boards -----

// BoardHooks connect the panel to the boards feature.
type BoardHooks struct {
	// List returns every board, and the panel shows them all: the
	// feature forgets the old ones. It runs on every refresh, whenever a
	// feature returns PanelsChangedMsg and after every ResultMsg, so it
	// must only read state kept in memory.
	List func() ([]activity.Board, error)
	// Open runs when the user presses Enter on a board card.
	Open func(a *App, b activity.Board) tea.Cmd
	// ToggleSaved runs when the user presses w on a board card: it saves
	// the board, or lets a saved one go back to auto.
	ToggleSaved func(a *App, b activity.Board) tea.Cmd
	// Delete runs when the user presses D on a board card: it asks, then
	// closes the board's windows and forgets it.
	Delete func(a *App, b activity.Board) tea.Cmd
}

var boardHooks BoardHooks

// RegisterBoards connects the panel to the boards. Without a registration
// the panel lists sessions only.
func RegisterBoards(h BoardHooks) { boardHooks = h }

// listBoards lists the boards, or none when no feature provides them.
func listBoards() ([]activity.Board, error) {
	if boardHooks.List == nil {
		return nil, nil
	}
	return boardHooks.List()
}

// BoardMsg asks the boards feature to act on a board: "open", "save" or
// "delete".
// The panel cannot reach the App, so it returns this message and the App
// dispatches it.
type BoardMsg struct {
	Board  activity.Board
	Action string
}

// ----- state -----

// activityItem is one card of the panel in display order.
type activityItem struct {
	project *activity.Project
	entry   activity.Entry
	key     string
}

// refreshActivity rebuilds the panel from the loaded sessions, stars and
// boards. Called after every load and every star toggle.
func (v *SessionsView) refreshActivity() {
	starred := map[string]bool{}
	if v.meta != nil {
		for _, id := range v.meta.StarredIDs() {
			starred[id] = true
		}
	}
	v.activityProjects = activity.Build(v.groups, activity.Options{
		Now:         timeNow(),
		ClosedFor:   v.activityClosed,
		OpenIdle:    v.activityOpenIdle,
		HideStarred: v.activityHideStarred,
		Starred:     starred,
		Boards:      v.activityBoards,
	})
	v.activityItemsCache = nil
	for pi := range v.activityProjects {
		p := &v.activityProjects[pi]
		for _, e := range p.Entries {
			v.activityItemsCache = append(v.activityItemsCache, activityItem{project: p, entry: e, key: e.Key(p.Path)})
		}
	}
	// Keep the selection on the same card; when it left the panel, stay
	// at the same position.
	if i := v.activityIndexOf(v.activitySel); i >= 0 {
		v.activityIdx = i
	} else if n := len(v.activityItemsCache); n > 0 {
		v.activityIdx = min(max(v.activityIdx, 0), n-1)
		v.activitySel = v.activityItemsCache[v.activityIdx].key
	} else {
		v.activityIdx = 0
		v.activitySel = ""
	}
}

func (v *SessionsView) activityIndexOf(key string) int {
	if key == "" {
		return -1
	}
	for i, it := range v.activityItemsCache {
		if it.key == key {
			return i
		}
	}
	return -1
}

// activityCursor is the card under the panel's cursor while the panel has
// the focus, or nil.
func (v *SessionsView) activityCursor() *activityItem {
	if v.mode != modeGroups || !v.activityFocus || v.activityRows() == 0 {
		return nil
	}
	if v.activityIdx < 0 || v.activityIdx >= len(v.activityItemsCache) {
		return nil
	}
	return &v.activityItemsCache[v.activityIdx]
}

// activityStarred returns the starred session with number key n (1..9).
func (v *SessionsView) activityStarred(n int) *domain.SessionSummary {
	for _, it := range v.activityItemsCache {
		if it.entry.Session != nil && it.entry.Star == n {
			return it.entry.Session
		}
	}
	return nil
}

// starredCount is how many starred sessions the panel holds.
func (v *SessionsView) starredCount() int {
	n := 0
	for _, it := range v.activityItemsCache {
		if it.entry.Starred {
			n++
		}
	}
	return n
}

// setActivityFocus gives the focus to the panel (true) or to the project
// list (false).
func (v *SessionsView) setActivityFocus(on bool) {
	v.activityFocus = on
	v.syncTableFocus()
}

// syncTableFocus keeps the project list's focus the opposite of the
// panel's: a blurred list ignores the arrows and dims its selection. A
// panel that is hidden, or has no room, gives the focus back.
func (v *SessionsView) syncTableFocus() {
	if v.activityFocus && v.mode == modeGroups && v.activityRows() == 0 {
		v.activityFocus = false
	}
	if !v.tableInitialized {
		return
	}
	blur := v.mode == modeGroups && v.activityFocus
	if v.table.Focused() != blur {
		return // already focused when it should be, blurred when it should be
	}
	if blur {
		v.table.Blur()
	} else {
		v.table.Focus()
	}
	v.table.SetStyles(tableStyles(blur))
}

// tableStyles are the list styles; dimmed is for a list without the focus.
func tableStyles(dimmed bool) table.Styles {
	st := table.DefaultStyles()
	st.Header = st.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(true)
	if dimmed {
		st.Selected = st.Selected.
			Foreground(lipgloss.Color("252")).
			Background(lipgloss.Color("238")).
			Bold(false)
	} else {
		st.Selected = st.Selected.
			Foreground(lipgloss.Color("229")).
			Background(lipgloss.Color("57")).
			Bold(true)
	}
	return st
}

// enterProjectOf opens the session list of the project that holds s and
// puts the cursor on it. Flows that end in that list (delete, move) start
// here when they are asked for from the panel.
func (v *SessionsView) enterProjectOf(s *domain.SessionSummary) *domain.SessionSummary {
	for gi := range v.groups {
		for si := range v.groups[gi].Sessions {
			if v.groups[gi].Sessions[si].ID != s.ID {
				continue
			}
			v.activityFocus = false
			v.selected = &v.groups[gi]
			v.cursorSessionID = s.ID
			v.mode = modeDetail
			v.rebuildTable()
			return &v.groups[gi].Sessions[si]
		}
	}
	return s
}

// ----- keys -----

// handleActivityKey handles a key while the panel has the focus. Keys it
// does not claim (refresh, help, star numbers, commands) fall through to
// the list's handler.
func (v *SessionsView) handleActivityKey(k tea.KeyMsg) (tea.Cmd, bool) {
	n := len(v.activityItemsCache)
	switch k.String() {
	case "tab", "shift+tab", "esc":
		v.setActivityFocus(false)
		return nil, true
	case "j", "down":
		v.stepActivity(0, 1)
		return nil, true
	case "k", "up":
		v.stepActivity(0, -1)
		return nil, true
	case "l", "right":
		v.stepActivity(1, 0)
		return nil, true
	case "h", "left":
		v.stepActivity(-1, 0)
		return nil, true
	case "g", "home":
		v.moveActivity(-n)
		return nil, true
	case "G", "end":
		v.moveActivity(n)
		return nil, true
	case "enter":
		return v.openActivityItem(), true
	case "d":
		if it := v.activityCursor(); it != nil && it.entry.Session != nil {
			v.describedSession = it.entry.Session
			v.returnTo = modeGroups
			v.mode = modeDescribeSession
		}
		return nil, true
	case "s":
		return v.toggleStarOnCursor(), true
	case "B":
		v.toggleBoardsMinimized()
		return nil, true
	case "M":
		return v.messageTarget(), true
	case "w":
		if it := v.activityCursor(); it != nil {
			if it.entry.Board == nil {
				v.Info("w saves a board: move to its card")
				return nil, true
			}
			b := *it.entry.Board
			return func() tea.Msg { return BoardMsg{Board: b, Action: "save"} }, true
		}
		return nil, true
	case "D":
		if it := v.activityCursor(); it != nil {
			if it.entry.Board == nil {
				v.Info("D closes and deletes a board: move to its card")
				return nil, true
			}
			b := *it.entry.Board
			return func() tea.Msg { return BoardMsg{Board: b, Action: "delete"} }, true
		}
		return nil, true
	case "backspace":
		return nil, true
	}
	return nil, false
}

func (v *SessionsView) moveActivity(delta int) {
	n := len(v.activityItemsCache)
	if n == 0 {
		return
	}
	v.activityIdx = min(max(v.activityIdx+delta, 0), n-1)
	v.activitySel = v.activityItemsCache[v.activityIdx].key
}

// stepActivity moves the cursor to the nearest card in a direction, as the
// cards sit on screen. Left and right go to the nearest card that shares
// lines with the current one. Up and down go to the project of the nearest
// card that way (the same project when it has another row); inside it, a
// board goes to its board, and a session to the nearest row, counted from
// where cards start so a framed board taller than its sessions does not
// win, then to the nearest column. At an edge the cursor stays.
func (v *SessionsView) stepActivity(dx, dy int) {
	_, rects := v.activityLines(v.activityInner())
	if v.activityIdx >= len(rects) {
		return
	}
	items := v.activityItemsCache
	cur := rects[v.activityIdx]
	center := func(r cardRect) int { return r.left + r.right }
	best, bestScore := -1, [3]int{}
	consider := func(i int, score [3]int) {
		if best < 0 || score[0] < bestScore[0] ||
			score[0] == bestScore[0] && (score[1] < bestScore[1] || score[1] == bestScore[1] && score[2] < bestScore[2]) {
			best, bestScore = i, score
		}
	}

	if dx != 0 {
		for i, r := range rects {
			if i == v.activityIdx || r.top > cur.bottom || r.bottom < cur.top {
				continue
			}
			if dx > 0 && r.left > cur.right {
				consider(i, [3]int{r.left - cur.right, abs(r.top - cur.top), 0})
			} else if dx < 0 && r.right < cur.left {
				consider(i, [3]int{cur.left - r.right, abs(r.top - cur.top), 0})
			}
		}
	} else {
		beyond := func(r cardRect) bool {
			if dy < 0 {
				return r.bottom < cur.top
			}
			return r.top > cur.bottom
		}
		gap := func(r cardRect) int {
			if dy < 0 {
				return cur.top - r.bottom
			}
			return r.top - cur.bottom
		}
		near := -1
		for i, r := range rects {
			if i != v.activityIdx && beyond(r) && (near < 0 || gap(r) < gap(rects[near])) {
				near = i
			}
		}
		if near < 0 {
			return
		}
		fromBoard := items[v.activityIdx].entry.Board != nil
		for i, r := range rects {
			if i == v.activityIdx || !beyond(r) || items[i].project != items[near].project {
				continue
			}
			kind := 1
			if fromBoard && items[i].entry.Board != nil {
				kind = 0
			}
			consider(i, [3]int{kind, abs(r.top - cur.top), abs(center(r) - center(cur))})
		}
	}
	if best >= 0 {
		v.activityIdx = best
		v.activitySel = items[best].key
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// openActivityItem is Enter on a card: the window of an open session, a
// new terminal for a closed one, the board view for a board.
func (v *SessionsView) openActivityItem() tea.Cmd {
	it := v.activityCursor()
	if it == nil {
		return nil
	}
	if it.entry.Board != nil {
		b := *it.entry.Board
		return func() tea.Msg { return BoardMsg{Board: b, Action: "open"} }
	}
	return v.openSession(*it.entry.Session)
}

// openSession focuses the window of a running session, or resumes a
// closed one in a new terminal. A second claude on the same transcript
// would corrupt it.
func (v *SessionsView) openSession(s domain.SessionSummary) tea.Cmd {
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

// ----- layout -----

const (
	activityCardMin  = 42 // narrowest card; fewer columns below it
	activityMaxCols  = 4
	activityCardGap  = 2
	activityMinPanel = 5 // borders, title and one card
	activityMinList  = 5 // project rows the panel always leaves
)

// activityShown reports whether the panel is drawn at all in this mode.
func (v *SessionsView) activityShown() bool {
	if v.hideActivity || v.width < 60 {
		return false
	}
	switch v.mode {
	case modeGroups:
		return true
	case modeNew:
		// The short :new prompts float over the project list.
		return !v.newAskingTask && !v.newAskingDescription
	}
	return false
}

// activityInner is the width inside the panel's border and padding.
func (v *SessionsView) activityInner() int { return v.width - 4 }

func activityColumns(inner int) int {
	return min(max(inner/activityCardMin, 1), activityMaxCols)
}

// activityContentLines is how many lines the cards take at the current
// width, without the title.
func (v *SessionsView) activityContentLines() int {
	lines, _ := v.activityLines(v.activityInner())
	return max(len(lines), 1)
}

// projectGrid is how a project's cards are placed: sessions in a grid on
// the left and its boards stacked in a slot on the right edge, as framed
// cards or, minimized, as small squares. When the panel is too narrow for
// a second column, framed boards follow the sessions instead (slot 0).
type projectGrid struct {
	sessions, boards []int // indexes into the project's entries
	cols, cw         int   // session columns and card width
	slot             int   // width of the board slot; 0: none
	minimized        bool
}

const (
	boardSquareMin = 6
	boardBoxLines  = 4 // a framed board: border, two lines, border
	cardLines      = 2
)

func (v *SessionsView) projectLayout(p *activity.Project, inner int) projectGrid {
	var g projectGrid
	for i, e := range p.Entries {
		if e.Board != nil {
			g.boards = append(g.boards, i)
		} else {
			g.sessions = append(g.sessions, i)
		}
	}
	grid := func(width int) {
		g.cols = activityColumns(width)
		g.cw = (width - (g.cols-1)*activityCardGap) / g.cols
	}
	switch {
	case len(g.boards) == 0:
		grid(inner)
	case v.boardsMinimized():
		g.minimized = true
		for _, i := range g.boards {
			g.slot = max(g.slot, boardSquareWidth(p.Entries[i].Board))
		}
		grid(inner - g.slot - activityCardGap)
	case activityColumns(inner) >= 2:
		all := activityColumns(inner)
		cw := (inner - (all-1)*activityCardGap) / all
		grid(inner - cw - activityCardGap)
		g.slot = cw
	default:
		grid(inner)
	}
	return g
}

// boardsMinimized reports whether the panel draws every board as a square.
func (v *SessionsView) boardsMinimized() bool {
	return v.meta != nil && v.meta.BoardsMinimized()
}

// activityRows is the height of the panel: what its cards need, up to half
// of the space it shares with the project list, or more when the list
// leaves rows empty. 0 when it is hidden or does not fit.
func (v *SessionsView) activityRows() int {
	if !v.activityShown() {
		return 0
	}
	shared := v.height - v.listChrome() // the list's rows plus the panel
	room := max(shared/2, shared-max(len(v.displayRows), activityMinList))
	h := min(3+v.activityContentLines(), room)
	need := activityMinPanel
	if len(v.activityProjects) == 0 {
		need = 4 // borders, title and the line that says the panel is empty
	}
	if h < need {
		return 0
	}
	return h
}

// ----- drawing -----

var (
	activityTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	activitySelStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57")).Bold(true)
	waitingStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	workingStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
	doneStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("114"))
	openStyle          = lipgloss.NewStyle().Foreground(lipgloss.Color("46"))
	faintStyle         = lipgloss.NewStyle().Faint(true)
)

// renderActivity draws the panel box, exactly activityRows() lines tall.
func (v *SessionsView) renderActivity() string {
	rows := v.activityRows()
	if rows == 0 {
		return ""
	}
	inner := v.activityInner()
	view := rows - 3 // borders and title
	lines, rects := v.activityLines(inner)

	// Scroll so the selected card is on screen, with its project header
	// when it is the first card of the project.
	if v.activityIdx < len(rects) {
		top := rects[v.activityIdx].top
		if top > 0 && strings.HasPrefix(ansi.Strip(lines[top-1]), projectMark) {
			top-- // the project header right above
		}
		bottom := rects[v.activityIdx].bottom
		if top < v.activityOffset {
			v.activityOffset = top
		}
		if bottom >= v.activityOffset+view {
			v.activityOffset = bottom - view + 1
		}
	}
	v.activityOffset = min(max(v.activityOffset, 0), max(len(lines)-view, 0))

	title := v.activityTitle(inner, len(lines) > view)
	shown := lines[v.activityOffset:min(len(lines), v.activityOffset+view)]
	body := append([]string{title}, shown...)
	for len(body) < rows-2 {
		body = append(body, "")
	}
	border := lipgloss.Color("240")
	if v.activityFocus {
		border = lipgloss.Color("212")
	}
	return lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(border).
		Padding(0, 1).
		Width(v.width - 2).
		Render(strings.Join(body, "\n"))
}

// activityTitle is the first row: what the panel lists, and the counts.
func (v *SessionsView) activityTitle(inner int, overflow bool) string {
	scope := "open"
	if v.activityOpenIdle > 0 {
		scope += " (idle < " + spanShort(v.activityOpenIdle) + ")"
	}
	if !v.activityHideStarred {
		scope += " · starred"
	}
	if v.activityClosed > 0 {
		scope += " · closed < " + spanShort(v.activityClosed)
	}
	left := activityTitleStyle.Render("Activity") + "  " + faintStyle.Render(scope)

	c := activity.Count(v.activityProjects)
	var parts []string
	if c.Waiting == 1 {
		parts = append(parts, waitingStyle.Render("1 needs you"))
	} else if c.Waiting > 1 {
		parts = append(parts, waitingStyle.Render(fmt.Sprintf("%d need you", c.Waiting)))
	}
	if c.Working > 0 {
		parts = append(parts, workingStyle.Render(fmt.Sprintf("%d working", c.Working)))
	}
	if c.Done > 0 {
		parts = append(parts, doneStyle.Render(fmt.Sprintf("%d done", c.Done)))
	}
	parts = append(parts, faintStyle.Render(fmt.Sprintf("%d open", c.Open)))
	if c.Boards > 0 {
		parts = append(parts, faintStyle.Render(plural(c.Boards, "board", "boards")))
	}
	if overflow && len(v.activityItemsCache) > 0 {
		parts = append(parts, faintStyle.Render(fmt.Sprintf("↕ %d/%d", v.activityIdx+1, len(v.activityItemsCache))))
	}
	return spread(left, strings.Join(parts, faintStyle.Render(" · ")), inner)
}

// cardBar starts every card line; the selected card starts with cardSel.
const (
	closedGlyph = "○"
	cardBar     = "▌"
	cardSel     = "▶"
	projectMark = "■"
)

// cardRect is where a card sits in the panel's lines: the first and last
// line, and the first and last cell.
type cardRect struct{ top, bottom, left, right int }

// activityLines draws every project header and card at width inner, and
// returns, for each card in display order, where it sits.
func (v *SessionsView) activityLines(inner int) (lines []string, rects []cardRect) {
	if len(v.activityProjects) == 0 {
		msg := "nothing open"
		if !v.activityHideStarred {
			msg = "nothing open or starred"
		}
		if v.activityClosed > 0 {
			msg += ", and no closed session used in the last " + spanText(v.activityClosed)
		}
		return []string{faintStyle.Render(msg)}, nil
	}
	rects = make([]cardRect, len(v.activityItemsCache))
	base := 0 // item index of the project's first entry
	for pi := range v.activityProjects {
		p := &v.activityProjects[pi]
		name, color := v.projectNameColor(p.Path)
		lines = append(lines, projectHeader(name, color, p, inner))
		g := v.projectLayout(p, inner)
		top := len(lines)
		place := func(i, line, left, w, h int) bool {
			if base+i < len(rects) {
				rects[base+i] = cardRect{top: line, bottom: line + h - 1, left: left, right: left + w - 1}
			}
			return v.activityFocus && base+i == v.activityIdx
		}
		board := func(i, line, left, w int) []string {
			b := p.Entries[i].Board
			if g.minimized {
				sel := place(i, line, left, w, cardLines)
				l1, l2 := boardSquare(b, color, w, sel)
				return []string{l1, l2}
			}
			return boardBox(b, color, w, place(i, line, left, w, boardBoxLines))
		}

		// Sessions: a grid on the left, two lines per card.
		var left []string
		for k, i := range g.sessions {
			r, c := k/g.cols, k%g.cols
			if c == 0 {
				left = append(left, "", "")
			}
			x := c * (g.cw + activityCardGap)
			l1, l2 := v.renderCard(p.Entries[i], color, g.cw, place(i, top+r*cardLines, x, g.cw, cardLines))
			at := r * cardLines
			left[at] = padRight(left[at], x) + l1
			left[at+1] = padRight(left[at+1], x) + l2
		}

		if g.slot == 0 {
			// Too narrow for a slot: framed boards follow the sessions.
			for _, i := range g.boards {
				left = append(left, board(i, top+len(left), 0, inner)...)
			}
			for _, l := range left {
				lines = append(lines, strings.TrimRight(l, " "))
			}
			base += len(p.Entries)
			continue
		}

		// Boards: stacked in the slot on the right edge.
		slotX := inner - g.slot
		var right []string
		for _, i := range g.boards {
			right = append(right, board(i, top+len(right), slotX, g.slot)...)
		}
		for j := 0; j < max(len(left), len(right)); j++ {
			l, r := "", ""
			if j < len(left) {
				l = left[j]
			}
			if j < len(right) {
				r = right[j]
			}
			if r != "" {
				l = padRight(l, slotX) + r
			}
			lines = append(lines, strings.TrimRight(l, " "))
		}
		base += len(p.Entries)
	}
	return lines, rects
}

// padRight pads s with spaces to w cells.
func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// boardBox is an expanded board: its name, state, workspaces and sessions
// in a frame of the project's colour, boardBoxLines tall and w wide.
func boardBox(b *activity.Board, color string, w int, selected bool) []string {
	l1 := "▣ " + lipgloss.NewStyle().Bold(true).Render("board "+b.Name)
	note := b.Note
	if note == "" {
		note = plural(b.Sessions, "session", "sessions")
	}
	when := "saved " + ageSince(b.SavedAt) + " ago"
	if b.State != "" && b.State != "open" && !b.Since.IsZero() {
		when = b.State + " " + ageSince(b.Since) + " ago"
	}
	in := w - 4 // borders and a space on each side
	body1 := spread(l1, boardStateText(b.State)+" · "+boardKindText(b), in)
	body2 := spread(faintStyle.Render(note), faintStyle.Render(when), in)
	if color == "" {
		color = "240"
	}
	frame := lipgloss.NewStyle().Foreground(lipgloss.Color(color))
	if selected {
		frame = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
		body1 = activitySelStyle.Render(ansi.Strip(body1))
		body2 = activitySelStyle.Render(ansi.Strip(body2))
	}
	edge := strings.Repeat("─", max(w-2, 0))
	return []string{
		frame.Render("╭" + edge + "╮"),
		frame.Render("│") + " " + body1 + " " + frame.Render("│"),
		frame.Render("│") + " " + body2 + " " + frame.Render("│"),
		frame.Render("╰" + edge + "╯"),
	}
}

// boardSquare is a minimized board: two lines in the project's colour, the
// board mark (◆ when saved) and state on top and its workspaces below.
func boardSquare(b *activity.Board, color string, w int, selected bool) (string, string) {
	mark := "▦"
	if b.Saved {
		mark += savedGlyph
	}
	switch b.State {
	case "suspended":
		mark += " ‖"
	case "closed":
		mark += " " + closedGlyph
	}
	style := lipgloss.NewStyle().Width(w).Align(lipgloss.Center).Bold(true)
	if selected {
		style = style.Inherit(activitySelStyle)
	} else {
		if color == "" {
			color = "240"
		}
		style = style.Background(lipgloss.Color(color)).Foreground(lipgloss.Color(clients.TextOn(color)))
	}
	ws := ansi.Truncate(boardSquareLabel(b), w-2, "…")
	return style.Render(mark), style.Render(ws)
}

// boardSquareWidth fits the workspace label, with a cell of margin.
func boardSquareWidth(b *activity.Board) int {
	return min(max(boardSquareMin, ansi.StringWidth(boardSquareLabel(b))+2), 14)
}

// boardSquareLabel is "ws 3" or "ws 3·5": the numbers of the workspaces,
// or their names when they have none.
func boardSquareLabel(b *activity.Board) string {
	var ids []string
	for _, w := range b.Workspaces {
		id, _, _ := strings.Cut(w, ":")
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "board"
	}
	return "ws " + strings.Join(ids, "·")
}

// projectNameColor is the name and colour a project is listed with.
func (v *SessionsView) projectNameColor(path string) (string, string) {
	name := pathutil.FriendlyName(path)
	if v.meta != nil {
		name = v.meta.DisplayName(path, name)
	}
	return name, v.colorOf(path, name).Background
}

// projectHeader is the line above a project's cards: a coloured square,
// the name, how many cards and the folder, then a rule to the edge.
func projectHeader(name, color string, p *activity.Project, inner int) string {
	head := colorName(projectMark+" ", color) + lipgloss.NewStyle().Bold(true).Render(colorName(name, color)) +
		"  " + faintStyle.Render(fmt.Sprintf("%d · %s", len(p.Entries), pathutil.Display(p.Path)))
	head = ansi.Truncate(head, inner, "…")
	if rest := inner - ansi.StringWidth(head) - 1; rest > 0 {
		head += " " + faintStyle.Render(strings.Repeat("─", rest))
	}
	return head
}

// renderCard draws the two lines of a session card, each exactly w cells
// wide.
func (v *SessionsView) renderCard(e activity.Entry, color string, w int, selected bool) (string, string) {
	s := *e.Session
	l1 := " " + ticketBadge(s, color) + " " + statusText(s)
	r1 := ""
	if e.Star > 0 {
		r1 = starGlyphStyle.Render("★" + strconv.Itoa(e.Star))
	} else if e.Starred {
		r1 = starGlyphStyle.Render("★")
	}
	l2 := " " + titleCell(s)
	var meta []string
	if s.ContextPct != nil {
		meta = append(meta, ctxText(*s.ContextPct))
	}
	meta = append(meta, faintStyle.Render(ageSince(s.LastActivity)))
	r2 := strings.Join(meta, faintStyle.Render(" · "))
	bar := colorName(cardBar, color)
	if selected {
		line1 := activitySelStyle.Render(cardSel + ansi.Strip(spread(l1, r1, w-1)))
		line2 := activitySelStyle.Render(cardSel + ansi.Strip(spread(l2, r2, w-1)))
		return line1, line2
	}
	return bar + spread(l1, r1, w-1), bar + spread(l2, r2, w-1)
}

// ageSince is how long ago t was, never negative: a clock that moved back
// shows "0s", not "-3s".
func ageSince(t time.Time) string {
	return humanAge(max(timeNow().Sub(t), 0))
}

// boardStateText colours the state of a board like the state of a
// session: open in green, suspended in orange, the rest faint.
// savedGlyph marks a saved board where there is no room for the word.
const savedGlyph = "◆"

// boardKindText says whether the user saved the board.
func boardKindText(b *activity.Board) string {
	if b.Saved {
		return lipgloss.NewStyle().Bold(true).Render(savedGlyph + " saved")
	}
	return faintStyle.Render("auto")
}

func boardStateText(state string) string {
	switch state {
	case "open":
		return openStyle.Render(state)
	case "suspended":
		return waitingStyle.Render(state)
	}
	return faintStyle.Render(state)
}

// ticketBadge is the main ticket on the project's colour, "no ticket"
// when the session has none.
func ticketBadge(s domain.SessionSummary, color string) string {
	t := ticketCell(s)
	if t == "" {
		return faintStyle.Render("no ticket")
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

// toggleBoardsMinimized draws every board of the panel as a square, or
// back as a framed card, and remembers the choice.
func (v *SessionsView) toggleBoardsMinimized() {
	if !v.anyBoard() {
		v.Info("no board in the activity panel")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if _, err := v.meta.ToggleBoardsMinimized(); err != nil {
		v.Error("save failed: " + err.Error())
	}
}

func (v *SessionsView) anyBoard() bool {
	for _, it := range v.activityItemsCache {
		if it.entry.Board != nil {
			return true
		}
	}
	return false
}

// ----- command -----

// toggleActivity hides or shows the panel and remembers the choice.
func (v *SessionsView) toggleActivity() {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	hidden, err := v.meta.ToggleActivityVisible()
	if err != nil {
		v.Error("save failed: " + err.Error())
		return
	}
	v.hideActivity = hidden
	if hidden {
		v.activityFocus = false
		v.Info("activity panel hidden (:activity shows it)")
	} else {
		v.Info("activity panel visible")
	}
	v.rebuildTable()
}

// setActivityClosed changes how long closed sessions stay in the panel,
// until claudio exits.
func (v *SessionsView) setActivityClosed(d time.Duration) {
	v.activityClosed = d
	v.refreshActivity()
	v.rebuildTable()
	what := "no closed sessions"
	if d > 0 {
		what = "closed sessions used in the last " + spanText(d)
	}
	v.Info("activity: " + what + " until claudio exits ([activity] closed_idle in config.toml keeps it)")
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

func init() {
	RegisterCommand(Command{
		Names: []string{"activity", "act"},
		Usage: ":activity [time]",
		Help:  "hide or show the activity panel; with a time (12h, 3d), how long closed sessions stay",
		Run: func(a *App, rest string) tea.Cmd {
			v := a.Sessions()
			rest = strings.TrimSpace(rest)
			if rest == "" {
				v.toggleActivity()
				return nil
			}
			d, err := config.ParseSpan(rest)
			if err != nil {
				v.Warn(":activity  |  :activity <time: 12h, 3d, 1w; a number is days>   (0: no closed sessions)")
				return nil
			}
			if v.hideActivity {
				v.toggleActivity()
			}
			v.setActivityClosed(d)
			return nil
		},
	})
}
