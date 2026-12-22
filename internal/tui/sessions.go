package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/tui/table"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/procs"
	"github.com/matiri132/claudio/internal/roadmap"
	"github.com/matiri132/claudio/internal/statusline"
	"github.com/matiri132/claudio/internal/terminal"
	"github.com/matiri132/claudio/internal/trash"
)

// timeNow is the clock used for every age shown on screen ("2m", "3d").
// Tests pin it so rendered output is reproducible.
var timeNow = time.Now

type sessionsLoadedMsg struct {
	groups    []domain.Group
	boards    []activity.Board
	boardsErr error
	err       error
}

type refreshTickMsg struct{}
type toastTickMsg time.Time
type spinnerTickMsg time.Time

// toastKind categorizes a transient message. Determines color and how long
// the toast lingers above the status bar before clearing.
type toastKind int

const (
	toastInfo toastKind = iota
	toastWarning
	toastError
)

type toast struct {
	Text   string
	Kind   toastKind
	Expiry time.Time
}

// spinnerFrames are the standard Braille-spinner glyphs used widely in TUIs.
// Rendered at the right edge of the status bar while a refresh is pending.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type resumeMsg struct {
	sessionID string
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
	modeMove
	modeConfirmMove
	modeConfirmGroupDelete
	modeConfirmConsolidate
	modeRoadmap
	modeHelp
	modeNew
)

var (
	bannerBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(0, 1).
			Height(4)
	bannerTitleStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("212"))
	bodyBorderStyle = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("240"))
	logoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("87"))

	// Banner palette: dim labels, cyan-bold values, blue-bold commands,
	// and three-step traffic-light coloring for the rate-limit percentages.
	metricLabelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	metricValueStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("87")).Bold(true)
	cmdStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("33")).Bold(true).Width(11)
	pctOKStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Bold(true)
	pctWarnStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	pctCritStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	pctStaleStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("244")) // gray, no bold — signals stale data
)

const (
	moveSelectCurrentRow = "[ use this directory as destination ]"
	moveParentRow        = "../"
)

const (
	moveRowUp         moveRowKind = iota // "../" — navigate to parent
	moveRowUseCurrent                    // "[ use this directory ]"
	moveRowDir                           // a real subdirectory
)

const (
	rowAutoGroup rowKind = iota
	rowUserGroup
)

// Plain glyphs used inside table cells. bubbles/table v1 measures column
// widths with go-runewidth which is not ANSI-aware, so any lipgloss escapes
// embedded in a cell get sliced mid-sequence and shove the next column out
// of alignment. Keep cells plain; only style markers when rendering outside
// the table (help line, describe card).
const (
	liveGlyph = "●"
	idleGlyph = "·"
)

var (
	liveDot = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render(liveGlyph)
	idleDot = lipgloss.NewStyle().Faint(true).Render(idleGlyph)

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

	// moveBorder wraps the directory picker to give it a floating look so
	// it's visually obvious the user is in a different mode (not just
	// browsing a list of sessions).
	moveBorder = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("87")).
			Padding(0, 1)

	starHotkeyStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("220")).
			Bold(true)
	starGlyphStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("220"))
)

type SessionsView struct {
	cfg                config.Config
	meta               *metadata.Store
	table              table.Model
	groups             []domain.Group
	selected           *domain.Group
	mode               viewMode
	returnTo           viewMode
	describedGroup     *domain.Group
	describedSession   *domain.SessionSummary
	pendingDelete      *domain.SessionSummary
	pendingRestore     *trash.Entry
	trashEntries       []trash.Entry
	roadmapItems       []roadmap.Item
	roadmapPath        string // resolved path of the BACKLOG.md that fed roadmapItems
	cursorRoadmapID    string
	pendingMoveSession *domain.SessionSummary
	pendingMoveDest    string
	pendingConsolidate *consolidatePending
	pendingGroupDelete string
	// :new state
	newBase                string          // resolved base directory for the new project
	newName                textinput.Model // project name, typed at the footer prompt
	newText                textarea.Model  // task (session flow) or description (project flow), typed in a card
	newInheritGroups       []string        // user-groups inherited from the cursor context
	moveSelectingNewBase   bool            // true while the picker is being reused by :new
	newAskingType          bool            // step 0: pick session-in-project vs new-project
	newAskingLocation      bool            // true when y/N confirming the recommended base
	newAskingDescription   bool            // true when typing the project description (used as /init arg)
	newAskingTask          bool            // session-flow: typing an optional initial task
	newConfirmingOverwrite bool            // true when prompting y/N to reuse an existing dir
	newTargetProject       *domain.Group   // for session-flow: which existing project to drop into
	moveBrowserDir         string
	moveEntries            []moveEntry
	moveCreateMode         bool
	moveCreate             textinput.Model // folder name typed in the :move browser
	cursorMoveName         string
	moveRowItems           []moveRowItem
	// activity panel (sessions_activity.go)
	activityProjects    []activity.Project // what the panel shows, rebuilt each refresh
	activityItemsCache  []activityItem     // its cards in display order
	activityBoards      []activity.Board   // boards from the last load
	activityClosed      time.Duration      // closed sessions within this; [activity] closed_idle, or :activity <span>
	activityOpenIdle    time.Duration      // open sessions idle longer leave; [activity] open_idle
	activityHideStarred bool               // [activity] show_starred = false
	activityFocus       bool               // the panel, not the project list, has the focus
	activitySel         string             // key of the selected card, kept across refreshes
	activityIdx         int                // index of the selected card
	activityOffset      int                // first content line on screen
	hideActivity        bool               // mirrors meta.HideActivity(); toggle via :activity
	boardsErr           string             // last error reading the boards, already shown
	displayRows         []displayRow
	expandedGroups      map[string]bool
	helpReturnTo        viewMode
	lastBuiltMode       viewMode
	tableInitialized    bool
	cursorGroupPath     string
	cursorUserGroup     string
	cursorSessionID     string
	cursorTrashID       string
	width               int
	height              int
	currentToast        *toast
	refreshing          bool
	spinnerFrame        int
}

func NewSessionsView(cfg config.Config, meta *metadata.Store) *SessionsView {
	v := &SessionsView{
		cfg:                 cfg,
		meta:                meta,
		expandedGroups:      map[string]bool{},
		activityClosed:      cfg.Activity.ClosedFor(),
		activityOpenIdle:    cfg.Activity.OpenIdleAfter(),
		activityHideStarred: !cfg.Activity.StarredShown(),
	}
	if meta != nil {
		v.hideActivity = meta.HideActivity()
	}
	v.rebuildTable()
	return v
}

func (v *SessionsView) Init() tea.Cmd {
	v.refreshing = true
	return tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), tickCmd(), toastTickCmd(), spinnerTickCmd())
}

// Info, Warn, Error push a transient toast. Callers don't need to compose
// commands — a long-running toast tick checks expiry. The latest call wins
// if multiple toasts are pushed in quick succession.
func (v *SessionsView) Info(text string)  { v.pushToast(toastInfo, text, 3*time.Second) }
func (v *SessionsView) Warn(text string)  { v.pushToast(toastWarning, text, 5*time.Second) }
func (v *SessionsView) Error(text string) { v.pushToast(toastError, text, 7*time.Second) }

func (v *SessionsView) pushToast(kind toastKind, text string, d time.Duration) {
	v.currentToast = &toast{Text: text, Kind: kind, Expiry: time.Now().Add(d)}
}

// CursorSession returns the session under the cursor when we're in a session-
// oriented mode (detail or describe-session). Used by command dispatchers
// that need a session target (`:delete`).
func (v *SessionsView) CursorSession() *domain.SessionSummary {
	switch v.mode {
	case modeGroups:
		if it := v.activityCursor(); it != nil {
			return it.entry.Session // nil on a board
		}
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

// resolveTargetCwd takes the user-typed target and returns an
// absolute existing directory. Supports `~/` for home and `..` (or
// `../...`) relative to `relativeTo` so users on a sub-dir project
// can type the parent without retyping the full path.
func resolveTargetCwd(input, relativeTo string) (string, error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", fmt.Errorf("target is empty")
	}
	if s == "~" {
		s = pathutil.Home()
	} else if strings.HasPrefix(s, "~/") {
		s = filepath.Join(pathutil.Home(), s[2:])
	}
	if !filepath.IsAbs(s) {
		base := relativeTo
		if base == "" {
			base = pathutil.Home()
		}
		s = filepath.Join(base, s)
	}
	s = filepath.Clean(s)
	if fi, err := os.Stat(s); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s is not an existing directory", s)
	}
	return s, nil
}

func (v *SessionsView) Update(msg tea.Msg) (*SessionsView, tea.Cmd) {
	out, cmd := v.update(msg)
	v.syncTableFocus()
	return out, cmd
}

func (v *SessionsView) update(msg tea.Msg) (*SessionsView, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		v.width = m.Width
		v.height = m.Height
		// Resize triggers a column-width recompute so the table grows or
		// shrinks with the viewport instead of staying at its launch widths.
		v.rebuildTable()
		if v.mode == modeNew {
			v.layoutNewFields()
		}
	case tea.KeyMsg:
		// In move-browser create-folder sub-state every key is text input or
		// a control of the prompt. Hand off before the global key switch.
		if v.mode == modeMove && v.moveCreateMode {
			return v, v.handleMoveCreateKey(m)
		}
		// :new prompt has its own key handling (typing a name, ctrl+d to
		// switch base, enter to commit). Same pattern as moveCreateMode.
		if v.mode == modeNew {
			return v, v.handleNewKey(m)
		}
		if v.mode == modeGroups && v.activityFocus {
			if cmd, ok := v.handleActivityKey(m); ok {
				return v, cmd
			}
		}
		switch m.String() {
		case "tab", "shift+tab":
			if v.mode == modeGroups && v.activityRows() > 0 {
				if len(v.activityItemsCache) == 0 {
					v.Info("nothing in the activity panel")
					return v, nil
				}
				v.setActivityFocus(true)
			}
			return v, nil
		case "r":
			return v, v.refreshCmd()
		case "enter", "l":
			return v, v.handleEnter()
		case "d":
			v.handleDescribe()
			return v, nil
		case "c":
			if v.mode == modeMove {
				v.moveCreateMode = true
				v.moveCreate = lineField()
				return v, nil
			}
		case "?":
			v.ToggleHelp()
			return v, nil
		case "s":
			if v.mode == modeDetail || v.mode == modeDescribeSession {
				return v, v.toggleStarOnCursor()
			}
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			if v.mode == modeGroups && v.activityRows() > 0 {
				return v, v.resumeStarred(int(m.String()[0] - '0'))
			}
		case "!", "@", "#", "$", "%", "^", "&", "*", "(":
			if v.mode == modeGroups && v.activityRows() > 0 {
				return v, v.unstarStarredAt(shiftDigitIndex(m.String()) + 1)
			}
		case "j", "k":
			if v.mode == modeGroups || v.mode == modeDetail || v.mode == modeTrash || v.mode == modeMove || v.mode == modeRoadmap {
				if m.String() == "j" {
					v.table.MoveDown(1)
				} else {
					v.table.MoveUp(1)
				}
				v.captureCursor()
			}
			return v, nil
		case "+":
			if v.mode == modeRoadmap {
				return v, v.adjustRoadmapVote(1)
			}
		case "-":
			if v.mode == modeRoadmap {
				return v, v.adjustRoadmapVote(-1)
			}
		case "f":
			if v.mode == modeRoadmap {
				return v, v.toggleRoadmapFlag()
			}
		case "y":
			if v.mode == modeConfirmDelete || v.mode == modeConfirmRestore || v.mode == modeConfirmMove || v.mode == modeConfirmGroupDelete || v.mode == modeConfirmConsolidate {
				return v, v.handleYes()
			}
		case "n":
			if v.mode == modeConfirmDelete || v.mode == modeConfirmRestore || v.mode == modeConfirmMove || v.mode == modeConfirmGroupDelete || v.mode == modeConfirmConsolidate {
				v.handleBack()
				return v, nil
			}
		case "esc":
			// `esc` always cancels the whole move flow regardless of depth.
			if v.mode == modeMove {
				v.exitMove()
				return v, nil
			}
			v.handleBack()
			return v, nil
		case "backspace", "h":
			if v.mode == modeMove {
				return v, v.moveGoUp()
			}
			v.handleBack()
			return v, nil
		}
	case sessionsLoadedMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("load failed: " + m.err.Error())
		}
		v.groups = m.groups
		v.activityBoards = m.boards
		// Every refresh reads the boards again: warn once per error,
		// not every five seconds.
		if m.boardsErr == nil {
			v.boardsErr = ""
		} else if m.boardsErr.Error() != v.boardsErr {
			v.boardsErr = m.boardsErr.Error()
			v.Warn("boards: " + v.boardsErr)
		}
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
		if v.mode == modeDescribeSession && v.describedSession != nil {
			// Described from a project's list, or from the activity panel.
			var fresh *domain.SessionSummary
			if v.selected != nil {
				fresh = findSession(v.selected.Sessions, v.describedSession.ID)
			} else {
				for gi := range v.groups {
					if fresh = findSession(v.groups[gi].Sessions, v.describedSession.ID); fresh != nil {
						break
					}
				}
			}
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
		v.refreshActivity()
		v.rebuildTable()
		if cmd := runLoadedObservers(v.cfg, m.groups); cmd != nil {
			return v, cmd
		}
	case PanelsChangedMsg:
		// A board may have been saved: show it without waiting for the
		// next refresh.
		if boards, err := listBoards(); err == nil {
			v.activityBoards = boards
			v.refreshActivity()
		}
		v.rebuildTable()
	case ResultMsg:
		switch {
		case m.Err != "":
			v.Error(m.Err)
		case m.Warn != "":
			v.Warn(m.Warn)
		case m.Info != "":
			v.Info(m.Info)
		}
		// A board command may have changed a board: the panel reads them
		// from memory, so showing the change costs nothing.
		if boards, err := listBoards(); err == nil && boardHooks.List != nil {
			v.activityBoards = boards
			v.refreshActivity()
		}
		if m.Reload {
			v.refreshing = true
			return v, tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), spinnerTickCmd())
		}
	case notifyFailedMsg:
		if !notifyWarned {
			notifyWarned = true
			v.Warn("notifications off: " + m.err.Error())
		}
	case trashLoadedMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("load trash failed: " + m.err.Error())
		}
		v.trashEntries = m.entries
		if v.pendingRestore != nil && findTrashEntry(m.entries, v.pendingRestore.SessionID) == nil {
			v.pendingRestore = nil
			if v.mode == modeConfirmRestore {
				v.mode = modeTrash
			}
		}
		v.rebuildTable()
	case roadmapLoadedMsg:
		v.refreshing = false
		v.roadmapPath = m.path
		if m.err != nil {
			v.Error("load roadmap failed: " + m.err.Error())
		}
		v.roadmapItems = v.sortRoadmap(m.items)
		v.rebuildTable()
	case resumeMsg:
		if m.err != nil {
			v.Error("resume failed: " + m.err.Error())
		} else {
			short := m.sessionID
			if len(short) > 8 {
				short = short[:8]
			}
			v.Info("spawned " + short + " • log: " + pathutil.Display(terminal.LogPath()))
		}
	case newProjectMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error(fmt.Sprintf("project at %s created (with CLAUDE.md) but claude launch failed: %v — log: %s",
				pathutil.Display(m.path), m.err, pathutil.Display(terminal.LogPath())))
		} else {
			v.Info("launched claude in " + pathutil.Display(m.path) + " • log: " + pathutil.Display(terminal.LogPath()))
		}
		// Reload sessions so the new project's first session appears as soon
		// as claude renders its first turn.
		v.refreshing = true
		return v, tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), spinnerTickCmd())
	case deleteResultMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("delete failed: " + m.err.Error())
		} else {
			v.Info("deleted → " + pathutil.Display(trash.Root()+"/"+m.sessionID))
		}
		v.mode = modeDetail
		v.pendingDelete = nil
		v.refreshing = true
		return v, tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), spinnerTickCmd())
	case restoreResultMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("restore failed: " + m.err.Error())
		} else {
			v.Info("restored → " + pathutil.Display(m.destPath))
		}
		v.mode = modeTrash
		v.pendingRestore = nil
		v.refreshing = true
		return v, tea.Batch(loadTrashCmd(), spinnerTickCmd())
	case moveDirLoadedMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("read dir failed: " + m.err.Error())
		}
		v.moveBrowserDir = m.dir
		v.moveEntries = m.entries
		v.rebuildTable()
	case moveResultMsg:
		v.refreshing = false
		if m.err != nil {
			v.Error("move failed: " + m.err.Error())
		} else {
			v.Info("moved → " + pathutil.Display(m.newPath))
		}
		v.pendingMoveSession = nil
		v.pendingMoveDest = ""
		v.mode = modeGroups
		v.selected = nil
		v.refreshing = true
		return v, tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), spinnerTickCmd())
	case consolidateResultMsg:
		v.refreshing = false
		switch {
		case m.err != nil && m.moved == 0:
			v.Error("consolidate failed: " + m.err.Error())
		case m.err != nil:
			v.Warn(fmt.Sprintf("consolidated %d/%d sessions into %s (with errors: %v)",
				m.moved, m.total, pathutil.Display(m.target), m.err))
		default:
			v.Info(fmt.Sprintf("consolidated %d sessions: %s → %s",
				m.moved, pathutil.Display(m.source), pathutil.Display(m.target)))
		}
		v.pendingConsolidate = nil
		v.mode = modeGroups
		v.selected = nil
		v.refreshing = true
		return v, tea.Batch(loadSessionsCmd(v.meta.MemberOwners()), spinnerTickCmd())
	case toastTickMsg:
		if v.currentToast != nil && time.Now().After(v.currentToast.Expiry) {
			v.currentToast = nil
		}
		return v, toastTickCmd()
	case spinnerTickMsg:
		if v.refreshing {
			v.spinnerFrame = (v.spinnerFrame + 1) % len(spinnerFrames)
			return v, spinnerTickCmd()
		}
		return v, nil
	case refreshTickMsg:
		return v, tea.Batch(v.refreshCmd(), tickCmd())
	}
	// Only route key/mouse events to the table when a table is being rendered.
	if v.mode == modeGroups || v.mode == modeDetail || v.mode == modeTrash || v.mode == modeMove {
		var cmd tea.Cmd
		v.table, cmd = v.table.Update(msg)
		v.captureCursor()
		return v, cmd
	}
	return v, nil
}

func (v *SessionsView) refreshCmd() tea.Cmd {
	v.refreshing = true
	var loadCmd tea.Cmd
	switch {
	case v.mode == modeTrash || v.mode == modeConfirmRestore:
		loadCmd = loadTrashCmd()
	case v.mode == modeMove:
		loadCmd = loadMoveDirCmd(v.moveBrowserDir)
	case v.mode == modeRoadmap:
		loadCmd = loadRoadmapCmd()
	default:
		loadCmd = loadSessionsCmd(v.meta.MemberOwners())
	}
	return tea.Batch(loadCmd, spinnerTickCmd())
}

func (v *SessionsView) handleEnter() tea.Cmd {
	switch v.mode {
	case modeGroups:
		if len(v.displayRows) == 0 {
			return nil
		}
		idx := v.table.Cursor()
		if idx < 0 || idx >= len(v.displayRows) {
			return nil
		}
		dr := v.displayRows[idx]
		switch dr.kind {
		case rowUserGroup:
			// Toggle expand/collapse and keep the cursor on this row.
			v.expandedGroups[dr.userGroup.Name] = !v.expandedGroups[dr.userGroup.Name]
			v.rebuildTable()
		case rowAutoGroup:
			v.selected = dr.autoGroup
			v.mode = modeDetail
			v.cursorSessionID = ""
			v.rebuildTable()
		}
		return nil
	case modeDetail, modeDescribeSession:
		return v.spawnSelected()
	case modeTrash:
		return v.requestRestore()
	case modeMove:
		return v.handleMoveEnter()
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
	return v.openSession(*s)
}

func (v *SessionsView) handleYes() tea.Cmd {
	switch v.mode {
	case modeConfirmDelete:
		if v.pendingDelete == nil {
			v.mode = modeDetail
			return nil
		}
		s := *v.pendingDelete
		v.refreshing = true
		return tea.Batch(deleteSessionCmd(s), spinnerTickCmd())
	case modeConfirmRestore:
		if v.pendingRestore == nil {
			v.mode = modeTrash
			return nil
		}
		id := v.pendingRestore.SessionID
		v.refreshing = true
		return tea.Batch(restoreTrashCmd(id), spinnerTickCmd())
	case modeConfirmMove:
		if v.pendingMoveSession == nil || v.pendingMoveDest == "" {
			v.mode = modeMove
			return nil
		}
		s := *v.pendingMoveSession
		dest := v.pendingMoveDest
		v.refreshing = true
		return tea.Batch(moveSessionCmd(s, dest), spinnerTickCmd())
	case modeConfirmGroupDelete:
		name := v.pendingGroupDelete
		if name == "" || v.meta == nil {
			v.mode = modeGroups
			return nil
		}
		if err := v.meta.DeleteGroup(name); err != nil {
			v.Error("delete group failed: " + err.Error())
		} else {
			v.Info("deleted group " + name)
		}
		if v.cursorUserGroup == name {
			v.cursorUserGroup = ""
		}
		v.pendingGroupDelete = ""
		v.mode = modeGroups
		v.rebuildTable()
		return nil
	case modeConfirmConsolidate:
		if v.pendingConsolidate == nil {
			v.mode = modeGroups
			return nil
		}
		p := *v.pendingConsolidate
		v.refreshing = true
		return tea.Batch(consolidateCmd(p.source, p.target), spinnerTickCmd())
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
	case modeConfirmGroupDelete:
		v.mode = modeGroups
		v.pendingGroupDelete = ""
	case modeConfirmConsolidate:
		v.mode = modeGroups
		v.pendingConsolidate = nil
	case modeHelp:
		v.mode = v.helpReturnTo
	case modeTrash:
		v.mode = modeGroups
		v.rebuildTable()
	case modeRoadmap:
		v.mode = modeGroups
		v.cursorRoadmapID = ""
		v.rebuildTable()
	case modeDetail:
		v.mode = modeGroups
		v.selected = nil
		v.rebuildTable()
	case modeMove:
		// `h`/`backspace` in the move browser are handled as moveGoUp at
		// the call site so they can return a tea.Cmd (load the parent dir).
		// Reaching this branch means handleBack was called from a path that
		// doesn't carry a Cmd back; fall through with no state change.
	}
}

func toastTickCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return toastTickMsg(t) })
}

func spinnerTickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return spinnerTickMsg(t) })
}

// bannerMinWidth and bannerMinHeight are the dimensions below which we hide
// the banner. Width: at 30/40/30 split below 100 cols, individual boxes
// would have to wrap their content lines (logo glyphs, cheatsheet command
// lines, metric strings). Height: below ~24 rows the banner crowds the
// table to a useless number of rows; better to hide and let the table
// breathe. Either condition triggers a clean hide instead of partial
// rendering.
const (
	bannerMinWidth  = 100
	bannerMinHeight = 24
)

func loadSessionsCmd(owner map[string]string) tea.Cmd {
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
		// Enrich each session with its last-known context% from the
		// statusline cache, if available. Single batched read avoids
		// per-row I/O during render.
		ctxData := statusline.ReadAllSessions()
		for i := range sessions {
			if d, ok := ctxData[sessions[i].ID]; ok && d != nil {
				pct := d.ContextWindow.UsedPercentage
				sessions[i].ContextPct = &pct
			}
		}
		enrichSessions(sessions)
		groups := domain.BuildGroups(sessions, pathutil.Home(), owner, pathutil.AccountHome())
		boards, boardsErr := listBoards()
		return sessionsLoadedMsg{groups: groups, boards: boards, boardsErr: boardsErr}
	}
}

// markLive flags the sessions a running claude works on. A process that
// names its session marks exactly that one, or none while its transcript is
// not on disk yet. Only a process that cannot name it falls back to a guess:
// the most recently active session in its cwd that no process claimed. The
// guess alone marked the wrong session whenever the open one was older than
// a closed one in the same folder, as with a session just resumed.
func markLive(sessions []domain.SessionSummary, live []procs.LiveProcess) {
	idxByID := map[string][]int{}
	for i, s := range sessions {
		idxByID[s.ID] = append(idxByID[s.ID], i)
	}
	pidsByCwd := map[string][]int{}
	for _, p := range live {
		if p.SessionID == "" {
			pidsByCwd[p.Cwd] = append(pidsByCwd[p.Cwd], p.PID)
			continue
		}
		for _, i := range idxByID[p.SessionID] {
			sessions[i].Live = true
			sessions[i].LivePID = p.PID
		}
	}
	idxByCwd := map[string][]int{}
	for i, s := range sessions {
		if s.Cwd != "" && !s.Live {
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

func resumeCmd(cfg config.Config, cwd, sessionID, windowTitle, title string) tea.Cmd {
	return func() tea.Msg {
		err := terminal.Spawn(cfg, launch.Options{Cwd: cwd, SessionID: sessionID, WindowTitle: windowTitle, Title: title})
		return resumeMsg{sessionID: sessionID, err: err}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return refreshTickMsg{} })
}
