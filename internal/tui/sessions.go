package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mxchxdx/ctui/internal/claudefs"
	"github.com/mxchxdx/ctui/internal/config"
	"github.com/mxchxdx/ctui/internal/domain"
	"github.com/mxchxdx/ctui/internal/metadata"
	"github.com/mxchxdx/ctui/internal/pathutil"
	"github.com/mxchxdx/ctui/internal/procs"
	"github.com/mxchxdx/ctui/internal/terminal"
	"github.com/mxchxdx/ctui/internal/trash"
)

type sessionsLoadedMsg struct {
	groups []domain.Group
	err    error
}

type trashLoadedMsg struct {
	entries []trash.Entry
	err     error
}

type refreshTickMsg struct{}

type resumeMsg struct {
	sessionID string
	err       error
}

type deleteResultMsg struct {
	sessionID string
	err       error
}

type restoreResultMsg struct {
	sessionID string
	destPath  string
	err       error
}

type viewMode int

const (
	modeGroups viewMode = iota
	modeDetail
	modeDescribeGroup
	modeDescribeSession
	modeConfirmDelete
	modeTrash
	modeConfirmRestore
)

var (
	liveDot  = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render("●")
	idleDot  = lipgloss.NewStyle().Faint(true).Render("·")
	liveText = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)

	cardBorder = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("57")).
			Padding(1, 2)
	cardLabel = lipgloss.NewStyle().
			Foreground(lipgloss.Color("245")).
			Width(18)
	cardValue = lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
	cardTitle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("212")).
			MarginBottom(1)
	cardWarn = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("214")).
			MarginBottom(1)
)

type SessionsView struct {
	cfg              config.Config
	meta             *metadata.Store
	table            table.Model
	groups           []domain.Group
	selected         *domain.Group
	mode             viewMode
	returnTo         viewMode
	describedGroup   *domain.Group
	describedSession *domain.SessionSummary
	pendingDelete    *domain.SessionSummary
	pendingRestore   *trash.Entry
	trashEntries     []trash.Entry
	lastBuiltMode    viewMode
	tableInitialized bool
	cursorGroupPath  string
	cursorSessionID  string
	cursorTrashID    string
	width            int
	height           int
	statusLine       string
	err              error
}

func NewSessionsView(cfg config.Config, meta *metadata.Store) *SessionsView {
	v := &SessionsView{cfg: cfg, meta: meta, statusLine: "loading…"}
	v.rebuildTable()
	return v
}

func (v *SessionsView) Init() tea.Cmd {
	return tea.Batch(loadSessionsCmd(), tickCmd())
}

// CursorGroup returns the group currently under the cursor in groups mode,
// or nil if the cursor isn't on a group row.
func (v *SessionsView) CursorGroup() *domain.Group {
	if v.mode != modeGroups {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.groups) {
		return nil
	}
	return &v.groups[idx]
}

// CursorSession returns the session under the cursor when we're in a session-
// oriented mode (detail or describe-session). Used by command dispatchers
// that need a session target (`:delete`).
func (v *SessionsView) CursorSession() *domain.SessionSummary {
	switch v.mode {
	case modeDescribeSession:
		return v.describedSession
	case modeDetail:
		if v.selected == nil {
			return nil
		}
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.selected.Sessions) {
			return nil
		}
		return &v.selected.Sessions[idx]
	}
	return nil
}

func (v *SessionsView) RenameGroup(path, name string) error {
	if v.meta == nil {
		return nil
	}
	if err := v.meta.SetName(path, name); err != nil {
		return err
	}
	v.rebuildTable()
	return nil
}

// RequestDelete validates the session under the cursor and opens the
// confirm-delete modal. Returns an error message suitable for the status
// line if the request is rejected (no cursor, live session, etc.).
func (v *SessionsView) RequestDelete() error {
	s := v.CursorSession()
	if s == nil {
		return fmt.Errorf(":delete needs a session row (in detail or describe view)")
	}
	if s.Live {
		return fmt.Errorf("session is live (pid %d) — refusing to delete", s.LivePID)
	}
	v.pendingDelete = s
	v.returnTo = modeDetail
	v.mode = modeConfirmDelete
	return nil
}

// OpenTrash switches to the trash view and triggers a load.
func (v *SessionsView) OpenTrash() tea.Cmd {
	v.mode = modeTrash
	v.statusLine = "loading trash…"
	v.rebuildTable()
	return loadTrashCmd()
}

func (v *SessionsView) Update(msg tea.Msg) (*SessionsView, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		v.width = m.Width
		v.height = m.Height
		v.table.SetHeight(maxInt(5, m.Height-6))
	case tea.KeyMsg:
		switch m.String() {
		case "r":
			return v, v.refreshCmd()
		case "enter", "l":
			return v, v.handleEnter()
		case "d":
			v.handleDescribe()
			return v, nil
		case "j", "k":
			// vim-style nav only does something when a table is in focus;
			// the arrow keys are handled through table.Update at the bottom
			// of this function.
			if v.mode == modeGroups || v.mode == modeDetail || v.mode == modeTrash {
				if m.String() == "j" {
					v.table.MoveDown(1)
				} else {
					v.table.MoveUp(1)
				}
				v.captureCursor()
			}
			return v, nil
		case "y":
			if v.mode == modeConfirmDelete || v.mode == modeConfirmRestore {
				return v, v.handleYes()
			}
		case "n":
			if v.mode == modeConfirmDelete || v.mode == modeConfirmRestore {
				v.handleBack()
				return v, nil
			}
		case "esc", "backspace", "h":
			v.handleBack()
			return v, nil
		}
	case sessionsLoadedMsg:
		v.err = m.err
		v.groups = m.groups
		if v.selected != nil {
			match := findGroup(m.groups, v.selected.Path)
			if match != nil {
				v.selected = match
			} else if v.mode == modeDetail || v.mode == modeDescribeGroup || v.mode == modeDescribeSession {
				v.mode = modeGroups
				v.selected = nil
				v.describedGroup = nil
				v.describedSession = nil
			}
		}
		if v.mode == modeDescribeSession && v.describedSession != nil && v.selected != nil {
			fresh := findSession(v.selected.Sessions, v.describedSession.ID)
			if fresh != nil {
				v.describedSession = fresh
			}
		}
		if v.mode == modeDescribeGroup && v.describedGroup != nil {
			v.describedGroup = findGroup(m.groups, v.describedGroup.Path)
			if v.describedGroup == nil {
				v.mode = modeGroups
			}
		}
		v.rebuildTable()
		live := countLive(m.groups)
		if v.err == nil {
			v.statusLine = fmt.Sprintf("%d groups • %d sessions • %d live • %s",
				len(m.groups), countSessions(m.groups), live, time.Now().Format("15:04:05"))
		}
	case trashLoadedMsg:
		v.err = m.err
		v.trashEntries = m.entries
		// If the pending-restore reference no longer exists in the trash, drop it.
		if v.pendingRestore != nil && findTrashEntry(m.entries, v.pendingRestore.SessionID) == nil {
			v.pendingRestore = nil
			if v.mode == modeConfirmRestore {
				v.mode = modeTrash
			}
		}
		v.rebuildTable()
		if v.err == nil {
			v.statusLine = fmt.Sprintf("%d in trash • %s", len(m.entries), time.Now().Format("15:04:05"))
		}
	case resumeMsg:
		if m.err != nil {
			v.statusLine = "resume failed: " + m.err.Error()
		} else {
			short := m.sessionID
			if len(short) > 8 {
				short = short[:8]
			}
			v.statusLine = "spawned " + short + " • log: " + pathutil.Display(terminal.LogPath())
		}
	case deleteResultMsg:
		if m.err != nil {
			v.statusLine = "delete failed: " + m.err.Error()
			v.mode = modeDetail
		} else {
			v.statusLine = "deleted → " + pathutil.Display(trash.Root()+"/"+m.sessionID)
			v.mode = modeDetail
		}
		v.pendingDelete = nil
		return v, loadSessionsCmd()
	case restoreResultMsg:
		if m.err != nil {
			v.statusLine = "restore failed: " + m.err.Error()
			v.mode = modeTrash
		} else {
			v.statusLine = "restored → " + pathutil.Display(m.destPath)
			v.mode = modeTrash
		}
		v.pendingRestore = nil
		return v, loadTrashCmd()
	case refreshTickMsg:
		return v, tea.Batch(v.refreshCmd(), tickCmd())
	}
	// Only route key/mouse events to the table when a table is being rendered.
	if v.mode == modeGroups || v.mode == modeDetail || v.mode == modeTrash {
		var cmd tea.Cmd
		v.table, cmd = v.table.Update(msg)
		v.captureCursor()
		return v, cmd
	}
	return v, nil
}

func (v *SessionsView) refreshCmd() tea.Cmd {
	if v.mode == modeTrash || v.mode == modeConfirmRestore {
		v.statusLine = "refreshing…"
		return loadTrashCmd()
	}
	v.statusLine = "refreshing…"
	return loadSessionsCmd()
}

func (v *SessionsView) handleEnter() tea.Cmd {
	switch v.mode {
	case modeGroups:
		if len(v.groups) == 0 {
			return nil
		}
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.groups) {
			return nil
		}
		v.selected = &v.groups[idx]
		v.mode = modeDetail
		v.cursorSessionID = ""
		v.rebuildTable()
		return nil
	case modeDetail, modeDescribeSession:
		return v.spawnSelected()
	case modeTrash:
		return v.requestRestore()
	}
	return nil
}

func (v *SessionsView) spawnSelected() tea.Cmd {
	var s *domain.SessionSummary
	if v.mode == modeDescribeSession {
		s = v.describedSession
	} else if v.selected != nil {
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.selected.Sessions) {
			return nil
		}
		s = &v.selected.Sessions[idx]
	}
	if s == nil {
		return nil
	}
	if s.Live {
		v.statusLine = fmt.Sprintf("session is live (pid %d) — refusing to resume to avoid corrupting transcript", s.LivePID)
		return nil
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = s.ProjectDecoded
	}
	v.statusLine = "spawning…"
	return resumeCmd(v.cfg, cwd, s.ID)
}

func (v *SessionsView) requestRestore() tea.Cmd {
	if len(v.trashEntries) == 0 {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.trashEntries) {
		return nil
	}
	v.pendingRestore = &v.trashEntries[idx]
	v.returnTo = modeTrash
	v.mode = modeConfirmRestore
	return nil
}

func (v *SessionsView) handleYes() tea.Cmd {
	switch v.mode {
	case modeConfirmDelete:
		if v.pendingDelete == nil {
			v.mode = modeDetail
			return nil
		}
		s := *v.pendingDelete
		v.statusLine = "deleting…"
		return deleteSessionCmd(s)
	case modeConfirmRestore:
		if v.pendingRestore == nil {
			v.mode = modeTrash
			return nil
		}
		id := v.pendingRestore.SessionID
		v.statusLine = "restoring…"
		return restoreTrashCmd(id)
	}
	return nil
}

func (v *SessionsView) handleDescribe() {
	switch v.mode {
	case modeGroups:
		if len(v.groups) == 0 {
			return
		}
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.groups) {
			return
		}
		v.describedGroup = &v.groups[idx]
		v.returnTo = modeGroups
		v.mode = modeDescribeGroup
	case modeDetail:
		if v.selected == nil {
			return
		}
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.selected.Sessions) {
			return
		}
		v.describedSession = &v.selected.Sessions[idx]
		v.returnTo = modeDetail
		v.mode = modeDescribeSession
	}
}

func (v *SessionsView) handleBack() {
	switch v.mode {
	case modeDescribeGroup, modeDescribeSession:
		v.mode = v.returnTo
		v.describedGroup = nil
		v.describedSession = nil
	case modeConfirmDelete:
		v.mode = modeDetail
		v.pendingDelete = nil
	case modeConfirmRestore:
		v.mode = modeTrash
		v.pendingRestore = nil
	case modeTrash:
		v.mode = modeGroups
		v.statusLine = ""
		v.rebuildTable()
	case modeDetail:
		v.mode = modeGroups
		v.selected = nil
		v.rebuildTable()
	}
}

func (v *SessionsView) ContentView() string {
	header, body := v.headerAndBody()
	status := lipgloss.NewStyle().Faint(true).Render(v.statusLine)
	if v.err != nil {
		status = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).
			Render("error: " + v.err.Error())
	}
	return strings.Join([]string{header, body, status}, "\n")
}

func (v *SessionsView) HelpLine() string {
	switch v.mode {
	case modeGroups:
		return renderHelp("[↵/l] open • [d] describe • [r] refresh • [:] cmd • [↑↓/jk] nav")
	case modeDetail:
		return renderHelp("[↵/l] resume • [d] describe • [esc/h] back • [r] refresh • [:] cmd  •  ● live (resume blocked)")
	case modeDescribeGroup:
		return renderHelp("[esc/h] back • [:] cmd")
	case modeDescribeSession:
		return renderHelp("[↵/l] resume • [esc/h] back • [:] cmd  •  ● live (resume blocked)")
	case modeConfirmDelete, modeConfirmRestore:
		return renderHelp("[y] confirm • [n / esc / h] cancel")
	case modeTrash:
		return renderHelp("[↵/l] restore • [esc/h] back • [r] refresh • [:] cmd • [↑↓/jk] nav")
	}
	return ""
}

func (v *SessionsView) SetStatus(s string) {
	v.statusLine = s
}

func (v *SessionsView) headerAndBody() (string, string) {
	switch v.mode {
	case modeGroups:
		return renderHeader("ctui  ▸  :sessions"), v.table.View()
	case modeDetail:
		path := "(none)"
		if v.selected != nil {
			path = pathutil.Display(v.selected.Path)
		}
		return renderHeader("ctui  ▸  :sessions  ▸  " + path), v.table.View()
	case modeDescribeGroup:
		return renderHeader("ctui  ▸  :describe group"), v.renderGroupCard()
	case modeDescribeSession:
		return renderHeader("ctui  ▸  :describe session"), v.renderSessionCard()
	case modeConfirmDelete:
		return renderHeader("ctui  ▸  :delete (confirm)"), v.renderConfirmDeleteCard()
	case modeTrash:
		return renderHeader("ctui  ▸  :trash"), v.table.View()
	case modeConfirmRestore:
		return renderHeader("ctui  ▸  :trash  ▸  restore (confirm)"), v.renderConfirmRestoreCard()
	}
	return "", ""
}

func renderHeader(s string) string {
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212")).Render(s)
}

func renderHelp(s string) string {
	return lipgloss.NewStyle().Faint(true).Render(s)
}

func (v *SessionsView) renderGroupCard() string {
	g := v.describedGroup
	if g == nil {
		return "(no group selected)"
	}
	auto := pathutil.FriendlyName(g.Path)
	displayName := auto
	hasOverride := false
	if v.meta != nil {
		displayName = v.meta.DisplayName(g.Path, auto)
		hasOverride = v.meta.HasOverride(g.Path)
	}
	rows := []string{
		cardTitle.Render("Project"),
		labelLine("Name:", displayName),
	}
	if hasOverride {
		rows = append(rows, labelLine("Auto Name:", auto))
	}
	rows = append(rows,
		labelLine("Working Dir:", g.Path),
		labelLine("Sessions:", fmt.Sprintf("%d", len(g.Sessions))),
		labelLine("Live Sessions:", fmt.Sprintf("%d", g.LiveSessions)),
		labelLine("Total Turns:", fmt.Sprintf("%d", g.TotalTurns)),
		labelLine("Total Tokens:", fmt.Sprintf("%d (%s)", g.TotalTokens, humanInt(g.TotalTokens))),
		labelLine("Last Activity:", fmt.Sprintf("%s (%s ago)",
			g.LastActivity.Format("2006-01-02 15:04:05"),
			humanAge(time.Since(g.LastActivity)))),
	)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderSessionCard() string {
	s := v.describedSession
	if s == nil {
		return "(no session selected)"
	}
	status := "idle"
	if s.Live {
		status = liveDot + " Live (pid " + fmt.Sprintf("%d", s.LivePID) + ")"
	}
	rows := []string{
		cardTitle.Render("Session"),
		labelLine("ID:", s.ID),
		labelLine("Title:", s.Title),
		labelLine("Working Dir:", s.DisplayPath()),
		labelLine("Model:", emptyDash(s.Model)),
		labelLine("Status:", status),
		labelLine("Started:", formatTime(s.StartedAt)),
		labelLine("Last Activity:", fmt.Sprintf("%s (%s ago)",
			formatTime(s.LastActivity), humanAge(time.Since(s.LastActivity)))),
		labelLine("Turns:", fmt.Sprintf("%d", s.Turns)),
		labelLine("User Messages:", fmt.Sprintf("%d", s.UserMsgs)),
		labelLine("Assistant Msgs:", fmt.Sprintf("%d", s.AssistantMsgs)),
		labelLine("Input Tokens:", fmt.Sprintf("%d", s.InputTokens)),
		labelLine("Output Tokens:", fmt.Sprintf("%d", s.OutputTokens)),
		labelLine("Cache Read:", fmt.Sprintf("%d", s.CacheReadTokens)),
		labelLine("Cache Creation:", fmt.Sprintf("%d", s.CacheCreationTokens)),
		labelLine("Total Tokens:", fmt.Sprintf("%d (%s)", s.TotalTokens(), humanInt(s.TotalTokens()))),
		labelLine("Transcript:", pathutil.Display(s.FilePath)),
		labelLine("File Size:", humanBytes(s.SizeBytes)),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmDeleteCard() string {
	s := v.pendingDelete
	if s == nil {
		return "(no session pending)"
	}
	dest := pathutil.Display(trash.Root() + "/" + s.ID + "/")
	rows := []string{
		cardWarn.Render("Confirm delete"),
		labelLine("Session:", s.Title),
		labelLine("Working Dir:", s.DisplayPath()),
		labelLine("Turns:", fmt.Sprintf("%d", s.Turns)),
		labelLine("Tokens:", humanInt(s.TotalTokens())),
		labelLine("Size:", humanBytes(s.SizeBytes)),
		"",
		cardValue.Render("Will move (gzipped) to "+dest),
		cardValue.Render("Recoverable from :trash"),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmRestoreCard() string {
	e := v.pendingRestore
	if e == nil {
		return "(no entry pending)"
	}
	rows := []string{
		cardTitle.Render("Confirm restore"),
		labelLine("Session:", e.Title),
		labelLine("Working Dir:", pathutil.Display(e.Cwd)),
		labelLine("Model:", emptyDash(e.Model)),
		labelLine("Turns:", fmt.Sprintf("%d", e.Turns)),
		labelLine("Size:", humanBytes(e.SizeBytes)),
		labelLine("Deleted:", fmt.Sprintf("%s (%s ago)",
			e.DeletedAt.Format("2006-01-02 15:04:05"),
			humanAge(time.Since(e.DeletedAt)))),
		"",
		cardValue.Render("Will restore to " + pathutil.Display(e.OriginalPath)),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) cardWidth() int {
	w := 90
	if v.width > 0 && v.width-4 < w {
		w = v.width - 4
	}
	if v.width > 100 {
		w = v.width - 6
	}
	if w < 60 {
		w = 60
	}
	return w
}

func labelLine(label, value string) string {
	return cardLabel.Render(label) + " " + cardValue.Render(value)
}

func emptyDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("2006-01-02 15:04:05")
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (v *SessionsView) rebuildTable() {
	height := 20
	if v.height > 0 {
		height = maxInt(5, v.height-6)
	}
	var cols []table.Column
	var rows []table.Row
	switch v.mode {
	case modeGroups, modeDescribeGroup:
		cols = groupColumns()
		rows = v.groupRows()
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		cols = detailColumns()
		if v.selected != nil {
			rows = detailRows(v.selected.Sessions)
		}
	case modeTrash, modeConfirmRestore:
		cols = trashColumns()
		rows = v.trashRows()
	}

	layoutKey := columnLayoutKey(v.mode)
	prevKey := columnLayoutKey(v.lastBuiltMode)
	if !v.tableInitialized || layoutKey != prevKey {
		t := table.New(
			table.WithColumns(cols),
			table.WithRows(rows),
			table.WithFocused(true),
			table.WithHeight(height),
		)
		st := table.DefaultStyles()
		st.Header = st.Header.
			BorderStyle(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("240")).
			BorderBottom(true).
			Bold(true)
		st.Selected = st.Selected.
			Foreground(lipgloss.Color("229")).
			Background(lipgloss.Color("57")).
			Bold(true)
		t.SetStyles(st)
		v.table = t
		v.tableInitialized = true
	} else {
		v.table.SetRows(rows)
		v.table.SetHeight(height)
	}
	v.lastBuiltMode = v.mode
	v.restoreCursor()
}

func columnLayoutKey(m viewMode) int {
	switch m {
	case modeGroups, modeDescribeGroup:
		return 1
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		return 2
	case modeTrash, modeConfirmRestore:
		return 3
	}
	return 0
}

func (v *SessionsView) captureCursor() {
	if !v.tableInitialized {
		return
	}
	idx := v.table.Cursor()
	if idx < 0 {
		return
	}
	switch v.mode {
	case modeGroups:
		if idx < len(v.groups) {
			v.cursorGroupPath = v.groups[idx].Path
		}
	case modeDetail:
		if v.selected != nil && idx < len(v.selected.Sessions) {
			v.cursorSessionID = v.selected.Sessions[idx].ID
		}
	case modeTrash:
		if idx < len(v.trashEntries) {
			v.cursorTrashID = v.trashEntries[idx].SessionID
		}
	}
}

func (v *SessionsView) restoreCursor() {
	switch v.mode {
	case modeGroups, modeDescribeGroup:
		if v.cursorGroupPath == "" {
			return
		}
		for i, g := range v.groups {
			if g.Path == v.cursorGroupPath {
				v.table.SetCursor(i)
				return
			}
		}
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		if v.cursorSessionID == "" || v.selected == nil {
			return
		}
		for i, s := range v.selected.Sessions {
			if s.ID == v.cursorSessionID {
				v.table.SetCursor(i)
				return
			}
		}
	case modeTrash, modeConfirmRestore:
		if v.cursorTrashID == "" {
			return
		}
		for i, e := range v.trashEntries {
			if e.SessionID == v.cursorTrashID {
				v.table.SetCursor(i)
				return
			}
		}
	}
}

func groupColumns() []table.Column {
	return []table.Column{
		{Title: " ", Width: 2},
		{Title: "PROJECT", Width: 20},
		{Title: "WORKING DIR", Width: 38},
		{Title: "SESSIONS", Width: 9},
		{Title: "TURNS", Width: 6},
		{Title: "TOKENS", Width: 10},
		{Title: "LAST", Width: 8},
	}
}

func (v *SessionsView) groupRows() []table.Row {
	rows := make([]table.Row, 0, len(v.groups))
	for _, g := range v.groups {
		marker := " "
		if g.LiveSessions > 0 {
			marker = liveDot
		}
		sessions := fmt.Sprintf("%d", len(g.Sessions))
		if g.LiveSessions > 0 {
			sessions = liveText.Render(fmt.Sprintf("%d/%d", g.LiveSessions, len(g.Sessions)))
		}
		name := pathutil.FriendlyName(g.Path)
		if v.meta != nil {
			name = v.meta.DisplayName(g.Path, name)
		}
		rows = append(rows, table.Row{
			marker,
			truncate(name, 19),
			truncate(pathutil.Display(g.Path), 37),
			sessions,
			fmt.Sprintf("%d", g.TotalTurns),
			humanInt(g.TotalTokens),
			humanAge(time.Since(g.LastActivity)),
		})
	}
	return rows
}

func detailColumns() []table.Column {
	return []table.Column{
		{Title: " ", Width: 2},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 30},
		{Title: "TITLE", Width: 36},
		{Title: "MODEL", Width: 18},
		{Title: "TURNS", Width: 6},
		{Title: "TOKENS", Width: 10},
		{Title: "LAST", Width: 8},
	}
}

func detailRows(ss []domain.SessionSummary) []table.Row {
	rows := make([]table.Row, 0, len(ss))
	for _, s := range ss {
		marker := idleDot
		if s.Live {
			marker = liveDot
		}
		rows = append(rows, table.Row{
			marker,
			truncate(pathutil.FriendlyName(s.DisplayPath()), 17),
			truncate(pathutil.Display(s.DisplayPath()), 29),
			truncate(s.Title, 35),
			truncate(shortModel(s.Model), 17),
			fmt.Sprintf("%d", s.Turns),
			humanInt(s.TotalTokens()),
			humanAge(time.Since(s.LastActivity)),
		})
	}
	return rows
}

func trashColumns() []table.Column {
	return []table.Column{
		{Title: "TITLE", Width: 38},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 30},
		{Title: "MODEL", Width: 18},
		{Title: "SIZE", Width: 9},
		{Title: "DELETED", Width: 8},
	}
}

func (v *SessionsView) trashRows() []table.Row {
	rows := make([]table.Row, 0, len(v.trashEntries))
	for _, e := range v.trashEntries {
		rows = append(rows, table.Row{
			truncate(e.Title, 37),
			truncate(pathutil.FriendlyName(e.Cwd), 17),
			truncate(pathutil.Display(e.Cwd), 29),
			truncate(shortModel(e.Model), 17),
			humanBytes(e.SizeBytes),
			humanAge(time.Since(e.DeletedAt)),
		})
	}
	return rows
}

func shortModel(m string) string {
	m = strings.TrimPrefix(m, "claude-")
	parts := strings.Split(m, "-")
	out := parts
	for i, p := range parts {
		if len(p) == 8 && isAllDigits(p) {
			out = parts[:i]
			break
		}
	}
	return strings.Join(out, "-")
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func loadSessionsCmd() tea.Cmd {
	return func() tea.Msg {
		root := claudefs.ProjectsRoot()
		files, err := claudefs.ListJSONLs(root)
		if err != nil {
			return sessionsLoadedMsg{err: err}
		}
		sessions := make([]domain.SessionSummary, 0, len(files))
		for _, f := range files {
			s, err := claudefs.ParseSummary(f)
			if err != nil {
				continue
			}
			sessions = append(sessions, s)
		}
		live, _ := procs.FindLiveProcesses()
		markLive(sessions, live)
		groups := domain.BuildGroups(sessions, pathutil.Home())
		return sessionsLoadedMsg{groups: groups}
	}
}

func loadTrashCmd() tea.Cmd {
	return func() tea.Msg {
		entries, err := trash.List()
		return trashLoadedMsg{entries: entries, err: err}
	}
}

func markLive(sessions []domain.SessionSummary, live []procs.LiveProcess) {
	pidsByCwd := map[string][]int{}
	for _, p := range live {
		pidsByCwd[p.Cwd] = append(pidsByCwd[p.Cwd], p.PID)
	}
	idxByCwd := map[string][]int{}
	for i, s := range sessions {
		if s.Cwd != "" {
			idxByCwd[s.Cwd] = append(idxByCwd[s.Cwd], i)
		}
	}
	for cwd, pids := range pidsByCwd {
		idxs := idxByCwd[cwd]
		if len(idxs) == 0 {
			continue
		}
		sort.Slice(idxs, func(a, b int) bool {
			return sessions[idxs[a]].LastActivity.After(sessions[idxs[b]].LastActivity)
		})
		for k := 0; k < len(pids) && k < len(idxs); k++ {
			sessions[idxs[k]].Live = true
			sessions[idxs[k]].LivePID = pids[k]
		}
	}
}

func resumeCmd(cfg config.Config, cwd, sessionID string) tea.Cmd {
	return func() tea.Msg {
		err := terminal.Spawn(cfg, cwd, sessionID)
		return resumeMsg{sessionID: sessionID, err: err}
	}
}

func deleteSessionCmd(s domain.SessionSummary) tea.Cmd {
	return func() tea.Msg {
		_, err := trash.Send(s)
		return deleteResultMsg{sessionID: s.ID, err: err}
	}
}

func restoreTrashCmd(sessionID string) tea.Cmd {
	return func() tea.Msg {
		dest, err := trash.Restore(sessionID)
		return restoreResultMsg{sessionID: sessionID, destPath: dest, err: err}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

func findGroup(gs []domain.Group, path string) *domain.Group {
	for i := range gs {
		if gs[i].Path == path {
			return &gs[i]
		}
	}
	return nil
}

func findSession(ss []domain.SessionSummary, id string) *domain.SessionSummary {
	for i := range ss {
		if ss[i].ID == id {
			return &ss[i]
		}
	}
	return nil
}

func findTrashEntry(es []trash.Entry, id string) *trash.Entry {
	for i := range es {
		if es[i].SessionID == id {
			return &es[i]
		}
	}
	return nil
}

func countSessions(gs []domain.Group) int {
	n := 0
	for _, g := range gs {
		n += len(g.Sessions)
	}
	return n
}

func countLive(gs []domain.Group) int {
	n := 0
	for _, g := range gs {
		n += g.LiveSessions
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func humanInt(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func humanAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
