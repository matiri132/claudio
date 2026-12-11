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

var (
	boardLister func() ([]activity.Board, error)
	boardOpener func(a *App, b activity.Board) tea.Cmd
)

// RegisterBoards connects the panel to the saved boards. list returns
// every saved board; the panel keeps those saved within its window of
// days. It runs on every refresh and whenever a feature returns
// PanelsChangedMsg, so it must only read state kept in memory. open runs
// when the user presses Enter on a board card. Without a registration the
// panel lists sessions only.
func RegisterBoards(list func() ([]activity.Board, error), open func(a *App, b activity.Board) tea.Cmd) {
	boardLister = list
	boardOpener = open
}

// listBoards lists the saved boards, or none when no feature provides them.
func listBoards() ([]activity.Board, error) {
	if boardLister == nil {
		return nil, nil
	}
	return boardLister()
}

// OpenBoardMsg asks the boards feature to open a board. The panel cannot
// reach the App, so it returns this message and the App dispatches it.
type OpenBoardMsg struct{ Board activity.Board }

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
		Now:     timeNow(),
		Days:    v.activityDays,
		Starred: starred,
		Boards:  v.activityBoards,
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
		v.moveActivity(1)
		return nil, true
	case "k", "up":
		v.moveActivity(-1)
		return nil, true
	case "g", "home":
		v.moveActivity(-n)
		return nil, true
	case "G", "end":
		v.moveActivity(n)
		return nil, true
	case "enter", "l":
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
	case "h", "backspace":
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

// openActivityItem is Enter on a card: the window of an open session, a
// new terminal for a closed one, the board view for a board.
func (v *SessionsView) openActivityItem() tea.Cmd {
	it := v.activityCursor()
	if it == nil {
		return nil
	}
	if it.entry.Board != nil {
		b := *it.entry.Board
		return func() tea.Msg { return OpenBoardMsg{Board: b} }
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
	cols := activityColumns(v.activityInner())
	lines := 0
	for _, p := range v.activityProjects {
		lines += 1 + 2*((len(p.Entries)+cols-1)/cols)
	}
	return max(lines, 1)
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
	if h < activityMinPanel {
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
	lines, at := v.activityLines(inner)

	// Scroll so the selected card is on screen, with its project header
	// when it is the first card of the project.
	if len(at) > 0 && v.activityIdx < len(at) {
		top := at[v.activityIdx]
		if top > 0 && strings.HasPrefix(ansi.Strip(lines[top-1]), projectMark) {
			top-- // the project header right above
		}
		bottom := at[v.activityIdx] + 1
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
	scope := "open · starred"
	if v.activityDays > 0 {
		scope += " · last " + plural(v.activityDays, "day", "days")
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

// activityLines draws every project header and card at width inner, and
// returns, for each card in display order, the line it starts on.
func (v *SessionsView) activityLines(inner int) (lines []string, at []int) {
	if len(v.activityProjects) == 0 {
		msg := "nothing open or starred"
		if v.activityDays > 0 {
			msg += ", and no session used in the last " + plural(v.activityDays, "day", "days")
		}
		return []string{faintStyle.Render(msg)}, nil
	}
	cols := activityColumns(inner)
	cw := (inner - (cols-1)*activityCardGap) / cols
	gap := strings.Repeat(" ", activityCardGap)
	idx := 0
	for pi := range v.activityProjects {
		p := &v.activityProjects[pi]
		name, color := v.projectNameColor(p.Path)
		lines = append(lines, projectHeader(name, color, p, inner))
		for start := 0; start < len(p.Entries); start += cols {
			var top, bottom []string
			for c := 0; c < cols; c++ {
				i := start + c
				if i >= len(p.Entries) {
					top = append(top, strings.Repeat(" ", cw))
					bottom = append(bottom, strings.Repeat(" ", cw))
					continue
				}
				selected := v.activityFocus && idx == v.activityIdx
				l1, l2 := v.renderCard(p.Entries[i], color, cw, selected)
				top = append(top, l1)
				bottom = append(bottom, l2)
				at = append(at, len(lines))
				idx++
			}
			lines = append(lines, strings.TrimRight(strings.Join(top, gap), " "), strings.TrimRight(strings.Join(bottom, gap), " "))
		}
	}
	return lines, at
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

// renderCard draws the two lines of a card, each exactly w cells wide.
func (v *SessionsView) renderCard(e activity.Entry, color string, w int, selected bool) (string, string) {
	var l1, r1, l2, r2 string
	if e.Board != nil {
		b := e.Board
		l1 = " ▣ " + lipgloss.NewStyle().Bold(true).Render("board "+b.Name)
		r1 = boardStateText(b.State)
		note := b.Note
		if note == "" {
			note = plural(b.Sessions, "session", "sessions")
		}
		l2 = " " + faintStyle.Render(note)
		when := "saved " + ageSince(b.SavedAt) + " ago"
		if b.State != "" && b.State != "open" && !b.Since.IsZero() {
			when = b.State + " " + ageSince(b.Since) + " ago"
		}
		r2 = faintStyle.Render(when)
	} else {
		s := *e.Session
		l1 = " " + ticketBadge(s, color) + " " + statusText(s)
		if e.Star > 0 {
			r1 = starGlyphStyle.Render("★" + strconv.Itoa(e.Star))
		} else if e.Starred {
			r1 = starGlyphStyle.Render("★")
		}
		l2 = " " + titleCell(s)
		var meta []string
		if s.ContextPct != nil {
			meta = append(meta, ctxText(*s.ContextPct))
		}
		meta = append(meta, faintStyle.Render(ageSince(s.LastActivity)))
		r2 = strings.Join(meta, faintStyle.Render(" · "))
	}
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

// setActivityDays changes the window of the panel until claudio exits.
func (v *SessionsView) setActivityDays(days int) {
	v.activityDays = days
	v.refreshActivity()
	v.rebuildTable()
	what := "open and starred sessions only"
	if days > 0 {
		what = "sessions used in the last " + plural(days, "day", "days")
	}
	v.Info("activity: " + what + " until claudio exits ([activity] days in config.toml keeps it)")
}

func init() {
	RegisterCommand(Command{
		Names: []string{"activity", "act"},
		Usage: ":activity [days]",
		Help:  "hide or show the activity panel; with a number, list that many days",
		Run: func(a *App, rest string) tea.Cmd {
			v := a.Sessions()
			rest = strings.TrimSpace(rest)
			if rest == "" {
				v.toggleActivity()
				return nil
			}
			days, err := strconv.Atoi(rest)
			if err != nil || days < 0 {
				v.Warn(":activity  |  :activity <days>   (0: open and starred only)")
				return nil
			}
			if v.hideActivity {
				v.toggleActivity()
			}
			v.setActivityDays(days)
			return nil
		},
	})
}
