package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/mover"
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
	groups []domain.Group
	err    error
}

type trashLoadedMsg struct {
	entries []trash.Entry
	err     error
}

type roadmapLoadedMsg struct {
	items []roadmap.Item
	path  string
	err   error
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

type deleteResultMsg struct {
	sessionID string
	err       error
}

type restoreResultMsg struct {
	sessionID string
	destPath  string
	err       error
}

type moveDirLoadedMsg struct {
	dir     string
	entries []moveEntry
	err     error
}

type moveResultMsg struct {
	sessionID string
	newPath   string
	err       error
}

type moveEntry struct {
	Name string
	Path string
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

// consolidatePending holds the state for an in-flight :consolidate
// confirmation. source is a copy (not a pointer) because the
// underlying groups slice gets rebuilt on every refresh and we'd lose
// the reference mid-confirmation otherwise.
type consolidatePending struct {
	source domain.Group
	target string
	count  int
}

// asciiLogo is the small claudio banner shown in the top-right of the
// screen. 3 lines × 19 visible columns in box-drawing chars so CLAUDIO
// reads recognizably even at the tighter banner widths. Figlet Standard
// at 7 letters would be ~34 cols wide and not fit the 26-col content
// area of the right banner box at 100-col terminals.
const asciiLogo = `╭─╮╷  ╭─╮╷ ╷┌─╮╷╭─╮
│  │  ├─┤│ ││ │││ │
╰─╯╰─╴╵ ╵╰─╯└─╯╵╰─╯`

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

// moveRowKind discriminates the synthetic rows in the directory picker so
// Enter dispatch doesn't rely on fragile index arithmetic.
type moveRowKind int

const (
	moveRowUp moveRowKind = iota // "../" — navigate to parent
	moveRowUseCurrent           // "[ use this directory ]"
	moveRowDir                  // a real subdirectory
)

type moveRowItem struct {
	kind  moveRowKind
	entry moveEntry // valid only when kind == moveRowDir
}

// rowKind discriminates entries in the groups-view display list.
type rowKind int

const (
	rowAutoGroup rowKind = iota
	rowUserGroup
)

// userGroupAgg holds the totals aggregated across the auto-groups that
// belong to a user-defined supergroup.
type userGroupAgg struct {
	Name         string
	Members      []*domain.Group
	SessionsTot  int
	LiveSessions int
	TurnsTot     int
	TokensTot    int
	LastActivity time.Time
}

// displayRow is a single line in the groups view: either an auto-detected
// project group or a user-defined supergroup container. Auto-groups that
// belong to at least one user-group are rendered indented beneath each of
// their containers and don't appear at the top level.
type displayRow struct {
	kind      rowKind
	autoGroup *domain.Group
	userGroup *userGroupAgg
	indent    bool
}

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
	liveDot  = lipgloss.NewStyle().Foreground(lipgloss.Color("46")).Render(liveGlyph)
	idleDot  = lipgloss.NewStyle().Faint(true).Render(idleGlyph)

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

	// starredBoxStyle outlines the "★ Starred" panel above the main list.
	// Gold border, distinct from the body box (gray) and the move picker
	// (cyan), so the eye lands on starred items first.
	starredBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("220")).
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
	newBase                string   // resolved base directory for the new project
	newNameBuf             string   // name buffer being typed at the footer prompt
	newInheritGroups       []string // user-groups inherited from the cursor context
	moveSelectingNewBase   bool     // true while the picker is being reused by :new
	newAskingType          bool     // step 0: pick session-in-project vs new-project
	newAskingLocation      bool     // true when y/N confirming the recommended base
	newAskingDescription   bool     // true when typing the project description (used as /init arg)
	newAskingTask          bool     // session-flow: typing an optional initial task
	newConfirmingOverwrite bool     // true when prompting y/N to reuse an existing dir
	newDescBuf             string   // buffer for the description (step 3 of the wizard)
	newTaskBuf             string   // session-flow: initial task prompt buffer
	newTargetProject       *domain.Group // for session-flow: which existing project to drop into
	moveBrowserDir     string
	moveEntries        []moveEntry
	moveCreateMode     bool
	moveCreateBuf      string
	cursorMoveName     string
	moveRowItems       []moveRowItem
	starredSessions    []domain.SessionSummary // populated each refresh, sorted by LastActivity desc
	hideStarred        bool                    // mirrors meta.HideStarred(); toggle via :starred
	displayRows        []displayRow
	expandedGroups     map[string]bool
	helpReturnTo       viewMode
	lastBuiltMode      viewMode
	tableInitialized   bool
	cursorGroupPath    string
	cursorUserGroup    string
	cursorSessionID    string
	cursorTrashID      string
	width              int
	height             int
	currentToast       *toast
	refreshing         bool
	spinnerFrame       int
}

func NewSessionsView(cfg config.Config, meta *metadata.Store) *SessionsView {
	v := &SessionsView{
		cfg:            cfg,
		meta:           meta,
		expandedGroups: map[string]bool{},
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

// CursorGroup returns the group currently under the cursor in groups mode,
// or nil if the cursor isn't on a group row.
func (v *SessionsView) CursorGroup() *domain.Group {
	if v.mode != modeGroups {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.displayRows) {
		return nil
	}
	dr := v.displayRows[idx]
	if dr.kind != rowAutoGroup {
		return nil
	}
	return dr.autoGroup
}

// CursorUserGroup returns the user-group at the cursor (or nil).
func (v *SessionsView) CursorUserGroup() *userGroupAgg {
	if v.mode != modeGroups {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.displayRows) {
		return nil
	}
	dr := v.displayRows[idx]
	if dr.kind != rowUserGroup {
		return nil
	}
	return dr.userGroup
}

// GroupNames exposes user-group names for `:group <verb> <name>` autocomplete.
func (v *SessionsView) GroupNames() []string {
	if v.meta == nil {
		return nil
	}
	return v.meta.GroupNames()
}

// CreateUserGroup forwards to metadata + emits a feedback toast.
func (v *SessionsView) CreateUserGroup(name string) {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.CreateGroup(name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("created group " + name)
	v.rebuildTable()
}

// AddCursorToGroup adds the auto-group under the cursor to the named user-group.
func (v *SessionsView) AddCursorToGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group add needs an auto-group row under the cursor")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.AddToGroup(g.Path, name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("added " + pathutil.FriendlyName(g.Path) + " → " + name)
	v.rebuildTable()
}

// RemoveCursorFromGroup is the inverse of AddCursorToGroup.
func (v *SessionsView) RemoveCursorFromGroup(name string) {
	g := v.CursorGroup()
	if g == nil {
		v.Warn(":group rm needs an auto-group row under the cursor")
		return
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if err := v.meta.RemoveFromGroup(g.Path, name); err != nil {
		v.Error(err.Error())
		return
	}
	v.Info("removed " + pathutil.FriendlyName(g.Path) + " from " + name)
	v.rebuildTable()
}

// RequestNew opens the new-project name prompt. The default base directory
// is computed by walking up one level from the "shortest" project path
// under the cursor:
//   - Auto-group:  filepath.Dir(group.Path)
//   - User-group:  filepath.Dir(shortest member path)
//   - Detail view: filepath.Dir(selected group.Path)
//
// The intent is that new projects land alongside their siblings under the
// same parent directory rather than nested inside an existing project.
// Ctrl+D from the prompt opens the directory picker so the user can
// override.
//
// The cursor context also seeds user-group inheritance: the new project
// joins the same user-group(s) as the cursor's item, so launching :new
// from inside a group bucket keeps the new entry visually grouped without
// a separate `:group add` step.
func (v *SessionsView) RequestNew() error {
	var (
		base       string
		inherit    []string
		hostingPrj *domain.Group // non-nil when there's an existing project the user could drop a session into
	)
	// Remember where the user invoked `:new` from — the project-list
	// (modeGroups) is ambiguous (session-here vs new-project), but the
	// session-list of a project (modeDetail) is not (always a new
	// session). We branch on this after settling base/inherit below.
	origin := v.mode
	switch v.mode {
	case modeGroups:
		if g := v.CursorGroup(); g != nil {
			base = filepath.Dir(g.Path)
			if v.meta != nil {
				inherit = v.meta.ProjectGroups(g.Path)
			}
			hostingPrj = g
		} else if ug := v.CursorUserGroup(); ug != nil {
			shortest := shortestMemberPath(ug)
			if shortest != "" {
				base = filepath.Dir(shortest)
			} else {
				base = configuredDefaultBase(v.cfg)
			}
			inherit = []string{ug.Name}
		} else {
			// No cursor → fall back to the configured default base so
			// `:new` always works, even from an empty view.
			base = configuredDefaultBase(v.cfg)
		}
	case modeDetail:
		if v.selected != nil {
			base = filepath.Dir(v.selected.Path)
			if v.meta != nil {
				inherit = v.meta.ProjectGroups(v.selected.Path)
			}
			hostingPrj = v.selected
		} else {
			base = configuredDefaultBase(v.cfg)
		}
	default:
		return fmt.Errorf(":new only works from :sessions or detail view")
	}
	if fi, err := os.Stat(base); err != nil || !fi.IsDir() {
		base = pathutil.Home()
	}
	v.newBase = clampToHome(base)
	v.newNameBuf = ""
	v.newDescBuf = ""
	v.newTaskBuf = ""
	v.newAskingType = false
	v.newAskingLocation = false
	v.newAskingDescription = false
	v.newAskingTask = false
	v.newConfirmingOverwrite = false
	v.newInheritGroups = inherit
	v.newTargetProject = nil
	v.mode = modeNew
	// Branch on (origin, hostingPrj):
	//   - modeDetail with a host    → already inside a project, `:new`
	//     unambiguously means "new session here". Skip step 0 and
	//     drop straight into the task-typing prompt.
	//   - modeGroups with a host    → ambiguous; surface step 0 so
	//     the user picks session vs project.
	//   - no host (any origin)      → only project creation makes
	//     sense; skip step 0 entirely.
	if hostingPrj != nil {
		v.newTargetProject = hostingPrj
		if origin == modeDetail {
			v.newAskingTask = true
		} else {
			v.newAskingType = true
		}
	}
	return nil
}

// configuredDefaultBase resolves cfg.New.DefaultBase to an absolute path,
// expanding `~/` and falling back to $HOME on empty or invalid input.
// The wizard uses this when no cursor context provides a smarter
// starting base.
func configuredDefaultBase(cfg config.Config) string {
	raw := strings.TrimSpace(cfg.New.DefaultBase)
	if raw == "" {
		return pathutil.Home()
	}
	if raw == "~" {
		return pathutil.Home()
	}
	if strings.HasPrefix(raw, "~/") {
		return filepath.Join(pathutil.Home(), raw[2:])
	}
	if filepath.IsAbs(raw) {
		return raw
	}
	return filepath.Join(pathutil.Home(), raw)
}

// RequestNewNamed is like RequestNew but skips the name-typing prompt and
// jumps straight to the location confirmation. Used when the user invokes
// `:new <name>` or `:n <name>` with the name baked into the command line.
func (v *SessionsView) RequestNewNamed(name string) error {
	if err := v.RequestNew(); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil // fall through to the normal typing flow
	}
	if strings.ContainsAny(name, "/\x00") {
		v.exitNew()
		return fmt.Errorf("project name contains invalid characters (no slashes)")
	}
	// Inline name means the user explicitly typed a project name → skip
	// the session-vs-project disambiguation and land on the location
	// confirm step. The session flow has its own verbs/UX (no name).
	v.newAskingType = false
	v.newTargetProject = nil
	v.newNameBuf = name
	v.newAskingLocation = true
	return nil
}

// shortestMemberPath returns the member path of a user-group with the
// fewest path components. Ties resolved by alphabetic order so the result
// is deterministic. Empty string when the group has no members.
func shortestMemberPath(ug *userGroupAgg) string {
	if ug == nil || len(ug.Members) == 0 {
		return ""
	}
	best := ug.Members[0].Path
	for _, m := range ug.Members[1:] {
		if c := strings.Count(m.Path, "/"); c < strings.Count(best, "/") {
			best = m.Path
		} else if c == strings.Count(best, "/") && m.Path < best {
			best = m.Path
		}
	}
	return best
}

// RequestGroupDelete validates the named group and opens the confirm modal.
func (v *SessionsView) RequestGroupDelete(name string) {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	if !v.meta.HasGroup(name) {
		v.Warn("group does not exist: " + name)
		return
	}
	v.pendingGroupDelete = name
	v.mode = modeConfirmGroupDelete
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
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadTrashCmd(), spinnerTickCmd())
}

// OpenRoadmap switches to the roadmap view and triggers a load of
// BACKLOG.md. The view is an interactive read of the canonical
// backlog file (resolved via roadmap.DefaultPath) — users can flag
// and upvote items, and the per-item state persists in projects.toml.
func (v *SessionsView) OpenRoadmap() tea.Cmd {
	v.mode = modeRoadmap
	v.cursorRoadmapID = ""
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadRoadmapCmd(), spinnerTickCmd())
}

// RequestMove validates the cursor session and opens the directory picker
// starting at the parent of the session's current cwd. Returns an error
// suitable for the status line if the request can't proceed.
func (v *SessionsView) RequestMove() (tea.Cmd, error) {
	s := v.CursorSession()
	if s == nil {
		return nil, fmt.Errorf(":move needs a session row (in detail or describe view)")
	}
	if s.Live {
		return nil, fmt.Errorf("session is live (pid %d) — refusing to move", s.LivePID)
	}
	startDir := filepath.Dir(s.Cwd)
	if startDir == "" || startDir == "." {
		startDir = pathutil.Home()
	}
	if fi, err := os.Stat(startDir); err != nil || !fi.IsDir() {
		startDir = pathutil.Home()
	}
	startDir = clampToHome(startDir)
	v.pendingMoveSession = s
	v.moveBrowserDir = startDir
	v.cursorMoveName = ""
	v.mode = modeMove
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadMoveDirCmd(startDir), spinnerTickCmd()), nil
}

// RequestMoveTo is the inline variant of RequestMove: bypasses the
// filesystem browser by accepting a typed target. Validates the
// target and jumps straight to modeConfirmMove with the same pending
// state the browser path would have set, so the existing confirm
// card and execution path are reused unchanged.
func (v *SessionsView) RequestMoveTo(target string) (tea.Cmd, error) {
	s := v.CursorSession()
	if s == nil {
		return nil, fmt.Errorf(":move-to needs a session row (in detail or describe view)")
	}
	if s.Live {
		return nil, fmt.Errorf("session is live (pid %d) — refusing to move", s.LivePID)
	}
	abs, err := resolveTargetCwd(target, s.Cwd)
	if err != nil {
		return nil, err
	}
	if abs == s.Cwd {
		return nil, fmt.Errorf("session is already at %s", abs)
	}
	cp := *s
	v.pendingMoveSession = &cp
	v.pendingMoveDest = abs
	v.mode = modeConfirmMove
	return nil, nil
}

// RequestConsolidate validates the cursor group and the typed target,
// then opens the consolidate-confirm card. The target is resolved
// with `~/` expansion and `..` relative to the source group's cwd, so
// the common case (merge a sub-dir project into its parent) reads as
// `:consolidate ..` when the cursor is on the sub-dir group.
func (v *SessionsView) RequestConsolidate(target string) (tea.Cmd, error) {
	g := v.CursorGroup()
	if g == nil {
		return nil, fmt.Errorf(":consolidate needs a project row (cursor on a group in :sessions view)")
	}
	if g.LiveSessions > 0 {
		return nil, fmt.Errorf("project has %d live session(s) — close them before consolidating", g.LiveSessions)
	}
	abs, err := resolveTargetCwd(target, g.Path)
	if err != nil {
		return nil, err
	}
	if abs == g.Path {
		return nil, fmt.Errorf("target is the same as the source (%s)", abs)
	}
	v.pendingConsolidate = &consolidatePending{
		source: *g,
		target: abs,
		count:  len(g.Sessions),
	}
	v.mode = modeConfirmConsolidate
	return nil, nil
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
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		v.width = m.Width
		v.height = m.Height
		// Resize triggers a column-width recompute so the table grows or
		// shrinks with the viewport instead of staying at its launch widths.
		v.rebuildTable()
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
		switch m.String() {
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
				v.moveCreateBuf = ""
				return v, nil
			}
		case "?":
			if v.mode == modeHelp {
				v.mode = v.helpReturnTo
			} else {
				v.helpReturnTo = v.mode
				v.mode = modeHelp
			}
			return v, nil
		case "s":
			if v.mode == modeDetail || v.mode == modeDescribeSession {
				return v, v.toggleStarOnCursor()
			}
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			if v.starredPanelMode() && !v.hideStarred {
				return v, v.resumeStarred(int(m.String()[0]-'1'))
			}
		case "!", "@", "#", "$", "%", "^", "&", "*", "(":
			if v.starredPanelMode() && !v.hideStarred {
				return v, v.unstarStarredAt(shiftDigitIndex(m.String()))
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
		if v.meta != nil {
			v.hideStarred = v.meta.HideStarred()
		}
		v.refreshStarred()
		v.rebuildTable()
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

// exitMove leaves the move flow entirely, dropping any pending state.
func (v *SessionsView) exitMove() {
	v.mode = modeDetail
	v.pendingMoveSession = nil
	v.pendingMoveDest = ""
	v.moveBrowserDir = ""
	v.moveEntries = nil
	v.moveCreateMode = false
	v.moveCreateBuf = ""
	v.cursorMoveName = ""
}

func (v *SessionsView) handleNewKey(k tea.KeyMsg) tea.Cmd {
	// Step 0: cursor on an existing project — `:new` is ambiguous, the
	// user picks session-in-this-project vs new-project.
	if v.newAskingType {
		switch k.String() {
		case "s", "S":
			v.newAskingType = false
			v.newAskingTask = true
			return nil
		case "p", "P":
			v.newAskingType = false
			v.newTargetProject = nil // taking the project-creation path; drop the host
			return nil
		case "esc":
			v.exitNew()
		}
		return nil
	}

	// Session-flow step 1: typing the optional initial task for a new
	// session in an existing project. Enter launches with the typed
	// task (or nothing if empty — claude opens without an initial
	// prompt). No /init here: that's project-creation territory.
	if v.newAskingTask {
		switch k.String() {
		case "enter":
			return v.spawnSessionInProject()
		case "esc":
			v.exitNew()
			return nil
		case "backspace":
			if v.newTaskBuf == "" {
				// Pop back to step 0 instead of exiting so the user can
				// re-pick session vs project without losing their place.
				v.newAskingTask = false
				v.newAskingType = true
				return nil
			}
			v.newTaskBuf = v.newTaskBuf[:len(v.newTaskBuf)-1]
			return nil
		case "space":
			v.newTaskBuf += " "
			return nil
		default:
			s := k.String()
			if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
				v.newTaskBuf += s
			}
			return nil
		}
	}

	// Step 4 (conditional): dir exists with no Claude sessions and the
	// user has to say y/n before we adopt it. Set by commitDescription.
	if v.newConfirmingOverwrite {
		switch k.String() {
		case "y", "Y":
			v.newConfirmingOverwrite = false
			name := strings.TrimSpace(v.newNameBuf)
			target := filepath.Join(v.newBase, name)
			return v.createAndSpawn(target, name, v.newDescBuf)
		case "n", "N", "esc":
			v.exitNew()
		}
		return nil
	}

	// Step 3: typing the project description. Sent to claude as the
	// argument of /init (so /init never runs empty). Refuses to advance
	// on blank input — the whole point of this step is forcing a
	// non-empty seed for the analysis.
	if v.newAskingDescription {
		switch k.String() {
		case "enter":
			if strings.TrimSpace(v.newDescBuf) == "" {
				v.Warn("description is empty — claudio refuses to launch /init blank")
				return nil
			}
			v.newAskingDescription = false
			return v.commitDescription()
		case "esc":
			v.exitNew()
			return nil
		case "backspace":
			if v.newDescBuf == "" {
				// Pop back to the location-confirm step instead of
				// exiting entirely so the user can adjust without
				// re-typing name + base from scratch.
				v.newAskingDescription = false
				v.newAskingLocation = true
				return nil
			}
			v.newDescBuf = v.newDescBuf[:len(v.newDescBuf)-1]
			return nil
		case "space":
			v.newDescBuf += " "
			return nil
		default:
			s := k.String()
			if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
				v.newDescBuf += s
			}
			return nil
		}
	}

	// Step 2: name is set, asking y/n on the suggested base. Reached
	// after Enter on the name prompt (or directly when invoked as
	// `:new <name>`).
	if v.newAskingLocation {
		switch k.String() {
		case "y", "Y", "enter":
			v.newAskingLocation = false
			v.newAskingDescription = true
			return nil
		case "n", "N":
			v.newAskingLocation = false
			v.moveSelectingNewBase = true
			v.moveBrowserDir = v.newBase
			v.cursorMoveName = ""
			v.mode = modeMove
			v.refreshing = true
			return tea.Batch(loadMoveDirCmd(v.newBase), spinnerTickCmd())
		case "esc":
			v.exitNew()
		}
		return nil
	}

	// Step 1 (default): typing the project name.
	switch k.String() {
	case "esc":
		v.exitNew()
		return nil
	case "enter":
		if strings.TrimSpace(v.newNameBuf) == "" {
			v.Warn("project name is empty")
			return nil
		}
		if strings.ContainsAny(v.newNameBuf, "/\x00") {
			v.Warn("project name contains invalid characters (no slashes)")
			return nil
		}
		v.newAskingLocation = true
		return nil
	case "ctrl+d":
		v.moveSelectingNewBase = true
		v.moveBrowserDir = v.newBase
		v.cursorMoveName = ""
		v.mode = modeMove
		v.refreshing = true
		return tea.Batch(loadMoveDirCmd(v.newBase), spinnerTickCmd())
	case "backspace":
		if v.newNameBuf == "" {
			v.exitNew()
			return nil
		}
		v.newNameBuf = v.newNameBuf[:len(v.newNameBuf)-1]
		return nil
	case "space":
		v.newNameBuf += " "
		return nil
	default:
		s := k.String()
		if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
			v.newNameBuf += s
		}
		return nil
	}
}

func (v *SessionsView) exitNew() {
	v.mode = modeGroups
	v.newBase = ""
	v.newNameBuf = ""
	v.newDescBuf = ""
	v.newTaskBuf = ""
	v.newInheritGroups = nil
	v.newTargetProject = nil
	v.moveSelectingNewBase = false
	v.newAskingType = false
	v.newAskingLocation = false
	v.newAskingDescription = false
	v.newAskingTask = false
	v.newConfirmingOverwrite = false
}

// spawnSessionInProject launches a fresh claude run inside the cursor
// project's cwd. No --resume (it's a new session), no /init (the
// project already has its CLAUDE.md). The typed task, if any, becomes
// claude's first user message; empty means claude opens blank and the
// user takes it from there.
func (v *SessionsView) spawnSessionInProject() tea.Cmd {
	if v.newTargetProject == nil {
		v.Error("internal: no target project recorded for new session")
		v.exitNew()
		return nil
	}
	cwd := v.newTargetProject.Path
	task := strings.TrimSpace(v.newTaskBuf)
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		v.Error("project cwd no longer exists: " + pathutil.Display(cwd))
		v.exitNew()
		return nil
	}
	v.Info("launching new session in " + pathutil.Display(cwd))
	v.exitNew()
	v.refreshing = true
	return tea.Batch(spawnNewSessionCmd(v.cfg, cwd, task), spinnerTickCmd())
}

// spawnNewSessionCmd is the session-flow analogue of spawnNewCmd:
// fresh session in an existing project. Critically does NOT inject
// /init (which is project-creation specific). The task is passed
// verbatim as the initial prompt; empty task means claude opens blank.
func spawnNewSessionCmd(cfg config.Config, cwd, task string) tea.Cmd {
	return func() tea.Msg {
		err := terminal.Spawn(cfg, cwd, "", task)
		return newProjectMsg{path: cwd, err: err}
	}
}

// commitDescription is the tail of the wizard: name + base + description
// are all set, now decide whether the target dir is adoptable (existing
// dir with no Claude sessions → ask y/n) or fresh (proceed immediately).
func (v *SessionsView) commitDescription() tea.Cmd {
	name := strings.TrimSpace(v.newNameBuf)
	target := filepath.Join(v.newBase, name)

	// If the dir exists, branch on whether Claude already has
	// transcripts there. With sessions → refuse (active project, the
	// user should :sessions into it). Without sessions → ask y/N so
	// the user can adopt an empty or CLAUDE.md-only directory.
	if _, err := os.Stat(target); err == nil {
		if hasClaudeSessionsAt(target) {
			v.Warn(fmt.Sprintf("%s already has Claude sessions — open it via :sessions", pathutil.Display(target)))
			v.exitNew()
			return nil
		}
		v.newConfirmingOverwrite = true
		return nil
	}
	return v.createAndSpawn(target, name, v.newDescBuf)
}

// createAndSpawn is the common tail of :new: mkdir (idempotent), seed
// CLAUDE.md only when it's missing (never overwrite a pre-existing one),
// register the new project under any inherited user-groups, and launch
// claude in the target dir. `desc` is the project description the user
// typed in step 3 — it becomes the argument of `/init` so claude's
// auto-analyzer gets non-empty seed text.
func (v *SessionsView) createAndSpawn(target, name, desc string) tea.Cmd {
	if err := os.MkdirAll(target, 0o755); err != nil {
		v.Error("create dir failed: " + err.Error())
		return nil
	}
	claudePath := filepath.Join(target, "CLAUDE.md")
	if _, err := os.Stat(claudePath); os.IsNotExist(err) {
		seed := fmt.Sprintf("# %s\n\n<!-- claudio-initialized project. Edit this file to describe the project for Claude. -->\n", name)
		if err := os.WriteFile(claudePath, []byte(seed), 0o644); err != nil {
			v.Warn("CLAUDE.md seed failed: " + err.Error())
		}
	}
	// Inherit user-group membership from the cursor context. Metadata
	// accepts paths without sessions, so the new project joins each group
	// immediately — once claude registers the first transcript there,
	// buildDisplayRows nests it under those user-groups automatically.
	var addedGroups []string
	if v.meta != nil {
		for _, gname := range v.newInheritGroups {
			if err := v.meta.AddToGroup(target, gname); err != nil {
				v.Warn(fmt.Sprintf("could not add to group %q: %v", gname, err))
				continue
			}
			addedGroups = append(addedGroups, gname)
		}
	}
	msg := "ready " + pathutil.Display(target)
	if len(addedGroups) > 0 {
		msg += " (added to: " + strings.Join(addedGroups, ", ") + ")"
	}
	msg += " — launching claude…"
	v.Info(msg)
	v.exitNew()
	v.refreshing = true
	return tea.Batch(spawnNewCmd(v.cfg, target, desc), spinnerTickCmd())
}

// hasClaudeSessionsAt reports whether Claude has at least one transcript
// JSONL for the given cwd. Uses the same path-encoding (/ -> -) Claude
// uses to find ~/.claude/projects/<encoded>/.
func hasClaudeSessionsAt(cwd string) bool {
	dir := filepath.Join(claudefs.ProjectsRoot(), mover.EncodeCwd(cwd))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".jsonl" {
			return true
		}
	}
	return false
}

// newProjectMsg flows back from spawnNewCmd so the result handler can use
// project-creation phrasing instead of the resume-failure copy.
type newProjectMsg struct {
	path string
	err  error
}

func spawnNewCmd(cfg config.Config, cwd, desc string) tea.Cmd {
	return func() tea.Msg {
		// Compose `/init <description>` as the first prompt so claude's
		// auto-analyzer has user-provided context (it never runs blank).
		// The description is required by the wizard so trimmed-empty
		// shouldn't reach here, but the guard keeps the contract local
		// to spawn rather than relying on caller hygiene.
		prompt := "/init"
		if d := strings.TrimSpace(desc); d != "" {
			prompt = "/init " + d
		}
		err := terminal.Spawn(cfg, cwd, "", prompt)
		return newProjectMsg{path: cwd, err: err}
	}
}

func (v *SessionsView) handleMoveCreateKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "esc":
		v.moveCreateMode = false
		v.moveCreateBuf = ""
		return nil
	case "enter":
		return v.commitMoveCreate()
	case "backspace":
		if v.moveCreateBuf == "" {
			v.moveCreateMode = false
			return nil
		}
		v.moveCreateBuf = v.moveCreateBuf[:len(v.moveCreateBuf)-1]
		return nil
	case "space":
		v.moveCreateBuf += " "
		return nil
	default:
		s := k.String()
		if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
			v.moveCreateBuf += s
		}
		return nil
	}
}

func (v *SessionsView) commitMoveCreate() tea.Cmd {
	name := strings.TrimSpace(v.moveCreateBuf)
	v.moveCreateMode = false
	v.moveCreateBuf = ""
	if name == "" {
		v.Warn("folder name is empty")
		return nil
	}
	if strings.ContainsAny(name, "/\x00") {
		v.Warn("folder name contains invalid characters")
		return nil
	}
	target := filepath.Join(v.moveBrowserDir, name)
	if err := os.Mkdir(target, 0o755); err != nil {
		v.Error("create folder failed: " + err.Error())
		return nil
	}
	v.Info("created " + pathutil.Display(target))
	v.cursorMoveName = name
	v.refreshing = true
	return tea.Batch(loadMoveDirCmd(v.moveBrowserDir), spinnerTickCmd())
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

func (v *SessionsView) handleMoveEnter() tea.Cmd {
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.moveRowItems) {
		return nil
	}
	item := v.moveRowItems[idx]
	switch item.kind {
	case moveRowUp:
		return v.moveGoUp()
	case moveRowUseCurrent:
		// Branch on which flow triggered the picker.
		if v.moveSelectingNewBase {
			v.newBase = v.moveBrowserDir
			v.moveSelectingNewBase = false
			v.mode = modeNew
			// Re-enter the location-confirm step with the freshly
			// picked base so the user reconfirms before advancing
			// to the description prompt (and isn't dropped back
			// into name typing with their name still in the buffer).
			if strings.TrimSpace(v.newNameBuf) != "" {
				v.newAskingLocation = true
			}
			return nil
		}
		v.pendingMoveDest = v.moveBrowserDir
		v.mode = modeConfirmMove
		return nil
	case moveRowDir:
		v.cursorMoveName = ""
		return loadMoveDirCmd(item.entry.Path)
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
		v.Warn(fmt.Sprintf("session is live (pid %d) — refusing to resume to avoid corrupting transcript", s.LivePID))
		return nil
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = s.ProjectDecoded
	}
	v.refreshing = true
	return tea.Batch(resumeCmd(v.cfg, cwd, s.ID), spinnerTickCmd())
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

func consolidateCmd(g domain.Group, target string) tea.Cmd {
	return func() tea.Msg {
		moved, err := mover.ConsolidateGroup(g, target)
		return consolidateResultMsg{
			source: g.Path,
			target: target,
			moved:  moved,
			total:  len(g.Sessions),
			err:    err,
		}
	}
}

type consolidateResultMsg struct {
	source string
	target string
	moved  int
	total  int
	err    error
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

func (v *SessionsView) moveGoUp() tea.Cmd {
	parent, ok := parentWithinHome(v.moveBrowserDir)
	if !ok {
		return nil // at the $HOME ceiling (or outside the home tree)
	}
	// Land the cursor on the dir we just came from so it's easy to step back in.
	v.cursorMoveName = filepath.Base(v.moveBrowserDir)
	return loadMoveDirCmd(parent)
}

func (v *SessionsView) ContentView() string {
	header, body := v.headerAndBody()
	// Modes that render a self-contained card (describe/confirm) shouldn't
	// also wrap in the outer body box — that would produce nested borders.
	if v.shouldBoxBody() {
		body = v.wrapBody(body)
	}
	var parts []string
	if banner := v.renderBanner(); banner != "" {
		parts = append(parts, banner)
	}
	if starred := v.renderStarredBox(); starred != "" {
		parts = append(parts, starred)
	}
	parts = append(parts, header, body)
	if toast := v.renderToast(); toast != "" {
		parts = append(parts, toast)
	}
	parts = append(parts, v.renderStatusBar())
	return strings.Join(parts, "\n")
}

// starredPanelMode reports whether the panel is allowed to render in the
// current view (overlay/card modes hide it to keep the focus on the
// modal). The user-toggle `hideStarred` is checked separately so the
// status-bar indicator can fire without the panel itself rendering.
func (v *SessionsView) starredPanelMode() bool {
	switch v.mode {
	case modeGroups, modeDetail, modeTrash, modeConfirmGroupDelete:
		return true
	}
	return false
}

// renderStarredBox produces the gold-bordered "★ Starred" panel above
// the body. Renders in any listing mode (groups / detail / trash) when
// the user hasn't hidden it via `:starred`. Each row is a numbered
// shortcut (1..9 resume, Shift+1..9 unstar) plus project / title / model
// / tokens / last-activity. Above starredVisible, a "+N more" footer
// line surfaces the overflow without growing the box past 9 rows.
func (v *SessionsView) renderStarredBox() string {
	if len(v.starredSessions) == 0 {
		return ""
	}
	if !v.starredPanelMode() {
		return ""
	}
	if v.hideStarred {
		return ""
	}
	if v.width < 60 {
		return ""
	}

	// Frame width is v.width-2 (so border lands at exactly v.width);
	// inner content area is that minus 2 padding cells.
	frameWidth := v.width - 2
	inner := frameWidth - 2

	visible := v.starredSessions
	overflow := 0
	if len(visible) > starredVisible {
		overflow = len(visible) - starredVisible
		visible = visible[:starredVisible]
	}

	rows := make([]string, 0, len(visible)+1)
	for i, s := range visible {
		rows = append(rows, formatStarredRow(i+1, s, inner))
	}
	if overflow > 0 {
		msg := fmt.Sprintf("+ %d more starred (open project to see)", overflow)
		rows = append(rows, lipgloss.NewStyle().Faint(true).Render(ansi.Truncate(msg, inner, "")))
	}

	body := strings.Join(rows, "\n")
	return starredBoxStyle.Width(frameWidth).Render(body)
}

// formatStarredRow lays out one starred-session row inside the panel.
// The contract: NEVER wrap. Timestamp stays glued to the right edge;
// title takes whatever is left after fixed columns. As `inner` shrinks
// we drop optional columns in priority order (model → tokens → project)
// and finally truncate the title down to a minimum.
//
// Columns are built as plain text padded with `ansi.StringWidth`-aware
// helpers so wide glyphs (★, ●) don't desync the alignment. Lipgloss
// styles are only applied at the very end to spans whose visual width
// we already know.
func formatStarredRow(num int, s domain.SessionSummary, inner int) string {
	const (
		hotkeyW = 3  // " 1 "
		starW   = 1  // "★"
		markerW = 1  // "●" or " "
		projW   = 16
		modelW  = 10
		tokensW = 7
		gapW    = 2 // standard inter-column gap
	)

	last := humanAge(timeNow().Sub(s.LastActivity))
	lastW := ansi.StringWidth(last)
	tokens := humanInt(s.TotalTokens())
	model := shortModel(s.Model)
	project := pathutil.FriendlyName(s.DisplayPath())

	// Mandatory: hotkey [sp] star [sp] marker [gap] title [gap] last
	// = 3+1+1+1+1+2+T+2+lastW
	mandatoryFixed := hotkeyW + 1 + starW + 1 + markerW + gapW + gapW + lastW
	titleBudget := inner - mandatoryFixed

	showProject := titleBudget-(projW+gapW) >= 12 // need >=12 cells left for title
	if showProject {
		titleBudget -= projW + gapW
	}
	showTokens := titleBudget-(tokensW+gapW) >= 12
	if showTokens {
		titleBudget -= tokensW + gapW
	}
	showModel := titleBudget-(modelW+gapW) >= 16
	if showModel {
		titleBudget -= modelW + gapW
	}
	if titleBudget < 4 {
		titleBudget = 4
	}

	marker := " "
	if s.Live {
		marker = liveGlyph
	}

	title := s.Title
	if title == "" {
		title = "(untitled)"
	}

	// Build raw (unstyled) row left-to-right, padded to known visual widths.
	var b strings.Builder
	b.WriteString(starHotkeyStyle.Render(fmt.Sprintf(" %d ", num)))
	b.WriteString(" ")
	b.WriteString(starGlyphStyle.Render("★"))
	b.WriteString(" ")
	b.WriteString(marker)
	b.WriteString("  ")
	if showProject {
		b.WriteString(padRightVisual(project, projW))
		b.WriteString("  ")
	}
	b.WriteString(padRightVisual(title, titleBudget))
	if showModel {
		b.WriteString("  ")
		b.WriteString(padRightVisual(model, modelW))
	}
	if showTokens {
		b.WriteString("  ")
		b.WriteString(padLeftVisual(tokens, tokensW))
	}
	b.WriteString("  ")
	b.WriteString(last)

	// Safety net: should already be inner cells wide, but if integer math
	// drifted (e.g. wide glyph in a project name) ansi.Truncate guarantees
	// no overflow past the right border.
	return ansi.Truncate(b.String(), inner, "")
}

// padRightVisual / padLeftVisual pad s with spaces so its visual width
// (ANSI-aware via ansi.StringWidth) equals w. If s is already wider, it
// is truncated to w using ansi.Truncate so wide glyphs and styles don't
// desync alignment.
func padRightVisual(s string, w int) string {
	cur := ansi.StringWidth(s)
	if cur > w {
		return ansi.Truncate(s, w, "")
	}
	if cur == w {
		return s
	}
	return s + strings.Repeat(" ", w-cur)
}

func padLeftVisual(s string, w int) string {
	cur := ansi.StringWidth(s)
	if cur > w {
		return ansi.Truncate(s, w, "")
	}
	if cur == w {
		return s
	}
	return strings.Repeat(" ", w-cur) + s
}

// shouldBoxBody reports whether the current mode renders a flat table body
// (and therefore benefits from an outer bordered box around it). Card-style
// modes already have their own borders so we leave them alone.
func (v *SessionsView) shouldBoxBody() bool {
	switch v.mode {
	case modeGroups, modeDetail, modeTrash, modeRoadmap:
		return true
	}
	return false
}

// wrapBody draws the bordered box around the main body. On terminals wide
// enough to contain the table at its responsive column widths plus the
// 2-char border, we stretch the box to the full terminal width so the
// right border lands at the right edge. On terminals too narrow for that,
// we fall back to letting the box hug the natural content — otherwise
// lipgloss would wrap each table cell to multiple lines. The per-line
// clip at App.View then trims overflow on the right.
func (v *SessionsView) wrapBody(body string) string {
	natural := lipgloss.Width(body)
	// lipgloss .Width(N) sets the FRAME width (everything inside the
	// border, padding included). The border itself adds 2 cells on top.
	// To land at exactly v.width visual columns we pass v.width-2.
	if v.width > 0 && v.width >= natural+2 {
		return bodyBorderStyle.Width(v.width - 2).Render(body)
	}
	return bodyBorderStyle.Render(body)
}

// Width exposes the current viewport width so App.View can clip the final
// composed output to fit narrow terminals without wrapping rows.
func (v *SessionsView) Width() int { return v.width }

// ClipLinesToWidth truncates each line of s to at most width visual columns,
// preserving ANSI escape sequences. This is the safety net that prevents
// long rows / banner boxes from wrapping when the terminal is narrower
// than the content's natural width.
func ClipLinesToWidth(s string, width int) string {
	if width <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if ansi.StringWidth(line) > width {
			lines[i] = ansi.Truncate(line, width, "")
		}
	}
	return strings.Join(lines, "\n")
}

// renderBanner produces the top three-box banner (Claude metrics, command
// cheatsheet, claudio ASCII logo). Skipped on narrow terminals where the
// three columns would not fit.
//
// Rate-limit percentages prefer the real values Claude writes to the
// statusline cache (only available when `claudio statusline install` has
// wired our script into Claude's settings). When the cache is missing or
// stale, we fall back to an approximation computed from JSONL aggregates
// against a user-tunable cap, and mark those rows with "~est" so the user
// can tell at a glance whether they're looking at truth or a guess.
func (v *SessionsView) renderBanner() string {
	if !v.bannerVisible() {
		return ""
	}
	line5h, line7d := v.renderMetricLines()
	metrics := []string{
		bannerTitleStyle.Render("Claude"),
		line5h,
		line7d,
		metricLabelStyle.Render("Live:    ") + " " +
			metricValueStyle.Render(fmt.Sprintf("%d", countLive(v.groups))),
		metricLabelStyle.Render("Sessions:") + " " +
			metricValueStyle.Render(fmt.Sprintf("%d", countSessions(v.groups))),
	}

	cheats := []string{
		bannerTitleStyle.Render("Cheatsheet"),
		"  " + cmdStyle.Render("<?>") + "  help / commands",
		"  " + cmdStyle.Render("<:rename>") + "  rename project",
		"  " + cmdStyle.Render("<:group>") + "  manage groups",
		"  " + cmdStyle.Render("<:q>") + "  quit",
	}

	logo := []string{
		bannerTitleStyle.Render("claudio"),
		logoStyle.Render(asciiLogo),
	}

	// Three boxes share the full terminal width. The split is 30/40/30 —
	// the logo box gets just enough; metrics and cheatsheet absorb most of
	// the slack as the terminal grows.
	// Each box's rendered visual width = .Width(N) + 2 (border). To make
	// the three boxes sum to exactly v.width we pass N-2 to each .Width().
	leftW := v.width * 30 / 100
	centerW := v.width * 40 / 100
	rightW := v.width - leftW - centerW
	left := bannerBoxStyle.Width(leftW - 2).Render(strings.Join(metrics, "\n"))
	center := bannerBoxStyle.Width(centerW - 2).Render(strings.Join(cheats, "\n"))
	right := bannerBoxStyle.Width(rightW - 2).Render(strings.Join(logo, "\n"))
	return lipgloss.JoinHorizontal(lipgloss.Top, left, center, right)
}

// renderMetricLines returns the two lines for the Claude box's rate-limit
// percentages (5h, 7d). Only source is the statusline JSON cache that
// Claude writes per session — we never recompute from JSONL aggregates
// because that double-counts cache reads vs. fresh input and produced
// nonsense values like 1329%.
//
// Staleness handling:
//   - Cache present and < 5min old → colored normally (green/yellow/red)
//   - Cache present and ≥ 5min old → both lines rendered in gray to
//     signal the values are stale (kept visible until Claude refreshes
//     the cache via its statusline hook, instead of disappearing).
//   - No cache at all → "(—)" placeholders so the banner layout
//     stays stable; user has to run `claudio statusline install`.
//
// Context% is intentionally NOT shown here — it's per-session, so the
// per-session column in the detail table carries it instead.
func (v *SessionsView) renderMetricLines() (line5h, line7d string) {
	d, mtime, err := statusline.ReadLatest()
	if err != nil || d == nil {
		muted := pctStaleStyle.Render("(—)")
		line5h = metricLabelStyle.Render("Used 5h: ") + " " + muted
		line7d = metricLabelStyle.Render("Used 7d: ") + " " + muted
		return
	}
	stale := timeNow().Sub(mtime) > 5*time.Minute
	line5h = metricLabelStyle.Render("Used 5h: ") + " " + colorPctStale(d.RateLimits.FiveHour.UsedPercentage, stale)
	if r := formatResetsIn(d.RateLimits.FiveHour.ResetsAt); r != "" {
		line5h += " " + metricLabelStyle.Render("in "+r)
	}
	line7d = metricLabelStyle.Render("Used 7d: ") + " " + colorPctStale(d.RateLimits.SevenDay.UsedPercentage, stale)
	if r := formatResetsIn(d.RateLimits.SevenDay.ResetsAt); r != "" {
		line7d += " " + metricLabelStyle.Render("in "+r)
	}
	return
}

// formatResetsIn renders the time-until-reset for a rate-limit window as a
// short human string (e.g. "4h32m", "3d12h", "45m"). Returns "" when the
// timestamp is missing or already in the past so callers can skip the
// segment instead of showing a nonsense countdown.
func formatResetsIn(resetsAt int64) string {
	if resetsAt <= 0 {
		return ""
	}
	until := time.Until(time.Unix(resetsAt, 0))
	if until <= 0 {
		return ""
	}
	totalMin := int(until.Minutes())
	h := totalMin / 60
	m := totalMin % 60
	d := h / 24
	h = h % 24
	switch {
	case d > 0:
		return fmt.Sprintf("%dd%dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

// colorPctStale returns a styled percentage string. When `stale` is set
// (statusline cache mtime > 5 min) it renders in muted gray regardless
// of severity, so the user can tell at a glance that the value is not
// fresh. Otherwise it color-codes by severity:
//   - green  for < 50%
//   - yellow for 50–80%
//   - red    for >= 80%
func colorPctStale(pct float64, stale bool) string {
	text := fmt.Sprintf("(%.0f%%)", pct)
	if stale {
		return pctStaleStyle.Render(text)
	}
	switch {
	case pct < 50:
		return pctOKStyle.Render(text)
	case pct < 80:
		return pctWarnStyle.Render(text)
	default:
		return pctCritStyle.Render(text)
	}
}

func (v *SessionsView) renderToast() string {
	if v.currentToast == nil || time.Now().After(v.currentToast.Expiry) {
		return ""
	}
	var style lipgloss.Style
	switch v.currentToast.Kind {
	case toastError:
		style = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	case toastWarning:
		style = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true)
	default:
		style = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	}
	return style.Render(v.currentToast.Text)
}

func (v *SessionsView) renderStatusBar() string {
	var text string
	switch v.mode {
	case modeTrash, modeConfirmRestore:
		text = fmt.Sprintf("%d in trash", len(v.trashEntries))
	case modeMove, modeConfirmMove:
		text = fmt.Sprintf("%d dirs • %s", len(v.moveEntries), pathutil.Display(v.moveBrowserDir))
	default:
		text = fmt.Sprintf("%d groups • %d sessions • %d live",
			len(v.groups), countSessions(v.groups), countLive(v.groups))
	}
	base := lipgloss.NewStyle().Faint(true).Render(text)
	// When the user has hidden the starred panel but starred sessions
	// still exist, surface the count as a small chip — the only reminder
	// that ★-resume hotkeys won't fire until they `:starred` again.
	if v.hideStarred && len(v.starredSessions) > 0 {
		chip := starHotkeyStyle.Render(fmt.Sprintf("★: %d", len(v.starredSessions)))
		base = chip + "  " + base
	}
	if v.refreshing {
		spin := lipgloss.NewStyle().Foreground(lipgloss.Color("220")).
			Render(spinnerFrames[v.spinnerFrame])
		return base + "    " + spin
	}
	return base
}

func (v *SessionsView) HelpLine() string {
	if v.mode == modeMove && v.moveCreateMode {
		cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
		prompt := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render("new folder: ")
		return prompt + v.moveCreateBuf + cursor
	}
	if v.mode == modeNew {
		// Step 0: ambiguous `:new` — pick session-in-this-project vs
		// new-project. Only shown when cursor was on a project.
		if v.newAskingType {
			projName := "(unknown)"
			if v.newTargetProject != nil {
				projName = pathutil.FriendlyName(v.newTargetProject.Path)
			}
			head := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).
				Render(fmt.Sprintf(`Create new:  [s] session in "%s"  •  [p] project  •  [esc] cancel`, projName))
			return head
		}
		// Session-flow step 1: typing the optional initial task. The
		// "(optional)" hint is the explicit signal that ↵ on empty is
		// a valid launch.
		if v.newAskingTask {
			projName := "(unknown)"
			if v.newTargetProject != nil {
				projName = pathutil.FriendlyName(v.newTargetProject.Path)
			}
			cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
			label := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).
				Render(fmt.Sprintf(`[1/1] Task for "%s" (optional, ↵ blank to skip): `, projName))
			help := renderHelp("  •  [↵] launch • [⌫ empty] back • [esc] cancel")
			return label + v.newTaskBuf + cursor + help
		}
		// Step 4 (conditional): the target dir already exists with no
		// sessions. Asking the user whether to adopt it.
		if v.newConfirmingOverwrite {
			target := filepath.Join(v.newBase, strings.TrimSpace(v.newNameBuf))
			warn := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214")).
				Render(fmt.Sprintf("%s exists (no Claude sessions yet) — adopt it as a new project? ", pathutil.Display(target)))
			return warn + renderHelp("[y] yes • [n / esc] cancel")
		}
		// Step 3: typing the project description. Sent as the
		// argument of /init so claude's analyzer has user context.
		if v.newAskingDescription {
			cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
			label := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).
				Render(fmt.Sprintf("[3/3] Describe the project (sent with /init for %q): ",
					strings.TrimSpace(v.newNameBuf)))
			help := renderHelp("  •  [↵] launch • [⌫ empty] back • [esc] cancel")
			return label + v.newDescBuf + cursor + help
		}
		// Step 2: name is set, asking y/n on the suggested base. Shows
		// the resolved target path so the user sees exactly what gets
		// created.
		if v.newAskingLocation {
			target := filepath.Join(v.newBase, strings.TrimSpace(v.newNameBuf))
			head := fmt.Sprintf("[2/3] Location: create %s", pathutil.Display(target))
			if len(v.newInheritGroups) > 0 {
				head += fmt.Sprintf(" (group: %s)", strings.Join(v.newInheritGroups, ", "))
			}
			head += "? "
			prompt := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render(head)
			return prompt + renderHelp("[y / ↵] yes • [n] pick another location • [esc] cancel")
		}
		// Step 1 (default): typing the project name. Label is explicit
		// about what's being asked for so the prompt doesn't read as a
		// free-form command line.
		cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
		head := fmt.Sprintf("[1/3] Project name (under %s", pathutil.Display(v.newBase))
		if len(v.newInheritGroups) > 0 {
			head += fmt.Sprintf(", group: %s", strings.Join(v.newInheritGroups, ", "))
		}
		head += "): "
		prompt := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render(head)
		help := renderHelp("  •  [↵] next • [esc] cancel • [ctrl+d] change base")
		return prompt + v.newNameBuf + cursor + help
	}
	switch v.mode {
	case modeGroups:
		return renderHelp("[↵/l] open • [d] describe • [1-9] resume ★ • [⇧1-9] unstar • [r] refresh • [:] cmd • [↑↓/jk] nav")
	case modeDetail:
		return renderHelp("[↵/l] resume • [d] describe • [s] star • [1-9 / ⇧1-9] ★ • [esc/h] back • [:] cmd")
	case modeDescribeGroup:
		return renderHelp("[esc/h] back • [:] cmd")
	case modeDescribeSession:
		return renderHelp("[↵/l] resume • [s] star • [esc/h] back • [:] cmd  •  ● live (resume blocked)")
	case modeConfirmDelete, modeConfirmRestore, modeConfirmMove, modeConfirmGroupDelete, modeConfirmConsolidate:
		return renderHelp("[y] confirm • [n / esc / h] cancel")
	case modeHelp:
		return renderHelp("[? / esc / h] close")
	case modeTrash:
		return renderHelp("[↵/l] restore • [esc/h] back • [r] refresh • [:] cmd • [↑↓/jk] nav")
	case modeRoadmap:
		return renderHelp("[+] upvote • [-] downvote • [f] flag • [r] reload • [esc/h] back • [↑↓/jk] nav")
	case modeMove:
		return renderHelp("[↵/l] enter • [h] up • [c] create folder • [esc] cancel • [↑↓/jk] nav")
	}
	return ""
}

func toastTickCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return toastTickMsg(t) })
}

func spinnerTickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg { return spinnerTickMsg(t) })
}

func (v *SessionsView) headerAndBody() (string, string) {
	switch v.mode {
	case modeGroups:
		return renderHeader("claudio  ▸  :sessions"), v.table.View()
	case modeDetail:
		path := "(none)"
		if v.selected != nil {
			path = pathutil.Display(v.selected.Path)
		}
		return renderHeader("claudio  ▸  :sessions  ▸  " + path), v.table.View()
	case modeDescribeGroup:
		return renderHeader("claudio  ▸  :describe group"), v.renderGroupCard()
	case modeDescribeSession:
		return renderHeader("claudio  ▸  :describe session"), v.renderSessionCard()
	case modeConfirmDelete:
		return renderHeader("claudio  ▸  :delete (confirm)"), v.renderConfirmDeleteCard()
	case modeTrash:
		return renderHeader("claudio  ▸  :trash"), v.table.View()
	case modeRoadmap:
		title := "claudio  ▸  :roadmap"
		if v.roadmapPath != "" {
			title += "  ▸  " + pathutil.Display(v.roadmapPath)
		}
		if len(v.roadmapItems) == 0 {
			body := "no items parsed from BACKLOG.md\n\nset $CLAUDIO_BACKLOG to override the lookup path, or place\nthe file next to the claudio binary."
			return renderHeader(title), body
		}
		return renderHeader(title), v.table.View()
	case modeConfirmRestore:
		return renderHeader("claudio  ▸  :trash  ▸  restore (confirm)"), v.renderConfirmRestoreCard()
	case modeMove:
		titleText := "claudio  ▸  :move  ▸  " + pathutil.Display(v.moveBrowserDir)
		var subtitle string
		switch {
		case v.moveSelectingNewBase:
			titleText = "claudio  ▸  :new  ▸  select base  ▸  " + pathutil.Display(v.moveBrowserDir)
			subtitle = lipgloss.NewStyle().Faint(true).Render(
				"picking base directory for new project — Enter on `[ use this directory ]` to confirm")
		case v.pendingMoveSession != nil:
			s := v.pendingMoveSession
			subtitle = lipgloss.NewStyle().Faint(true).Render(
				fmt.Sprintf("moving session %q (currently at %s)",
					truncate(s.Title, 50), pathutil.Display(s.Cwd)))
		}
		title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212")).Render(titleText)
		header := title
		if subtitle != "" {
			header = title + "\n" + subtitle
		}
		return header, moveBorder.Render(v.table.View())
	case modeConfirmMove:
		return renderHeader("claudio  ▸  :move  ▸  confirm"), v.renderConfirmMoveCard()
	case modeConfirmGroupDelete:
		return renderHeader("claudio  ▸  :group delete  ▸  confirm"), v.renderConfirmGroupDeleteCard()
	case modeConfirmConsolidate:
		return renderHeader("claudio  ▸  :consolidate  ▸  confirm"), v.renderConfirmConsolidateCard()
	case modeHelp:
		return renderHeader("claudio  ▸  :help"), v.renderHelpCard()
	case modeNew:
		// Reuse the groups view as the background; the prompt floats in
		// the footer (HelpLine) like moveCreateMode's "new folder" input.
		return renderHeader("claudio  ▸  :new"), v.table.View()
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
			humanAge(timeNow().Sub(g.LastActivity)))),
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
			formatTime(s.LastActivity), humanAge(timeNow().Sub(s.LastActivity)))),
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

func (v *SessionsView) renderHelpCard() string {
	rows := []string{
		cardTitle.Render("Help"),
		cardValue.Render("COMMANDS"),
		labelLine("  :sessions", "list project groups (default view)"),
		labelLine("  :trash", "open trash bin"),
		labelLine("  :roadmap", "browse BACKLOG.md (flag with f, vote with +/-)"),
		labelLine("  :rename <name>", "rename project (or :rename \"\" to clear)"),
		labelLine("  :move", "move session under cursor to a new cwd (browser)"),
		labelLine("  :move-to <cwd>", "inline form of :move — skips the browser"),
		labelLine("  :consolidate <cwd>", "merge cursor project into <cwd> (parent dir typical)"),
		labelLine("  :new", "from :sessions → ask [s]ession/[p]roject; inside a project → new session"),
		labelLine("  :delete", "delete session under cursor (with confirm)"),
		labelLine("  :group create N", "create user-group"),
		labelLine("  :group add N", "add cursor project to group (Tab completes)"),
		labelLine("  :group rm N", "remove cursor project from group"),
		labelLine("  :group delete N", "delete user-group (with confirm)"),
		labelLine("  :starred", "hide / show the ★ Starred panel"),
		labelLine("  :q / :quit", "exit claudio"),
		"",
		cardValue.Render("KEYS"),
		labelLine("  ↵ / l", "open / drill in / toggle user-group"),
		labelLine("  esc / h", "back / cancel"),
		labelLine("  ↑↓ / jk", "navigate"),
		labelLine("  d", "describe selected"),
		labelLine("  s", "star / unstar session (detail view)"),
		labelLine("  1..9", "resume Nth starred session (any listing view)"),
		labelLine("  Shift+1..9", "unstar Nth starred session (US layout)"),
		labelLine("  c", "create folder (in :move browser)"),
		labelLine("  r", "refresh"),
		labelLine("  :", "command mode"),
		labelLine("  Tab", "autocomplete in command mode"),
		labelLine("  ?", "this help"),
		labelLine("  Ctrl+C", "quit (safety)"),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmGroupDeleteCard() string {
	name := v.pendingGroupDelete
	if name == "" {
		return "(no group selected)"
	}
	if v.meta == nil {
		return "(no metadata store)"
	}
	memberPaths := v.meta.ProjectsInGroup(name)
	rows := []string{
		cardWarn.Render("Confirm group delete"),
		labelLine("Group:", name),
		labelLine("Members:", fmt.Sprintf("%d projects", len(memberPaths))),
	}
	if len(memberPaths) > 0 {
		maxName := 0
		for _, p := range memberPaths {
			fn := pathutil.FriendlyName(p)
			if len(fn) > maxName {
				maxName = len(fn)
			}
		}
		rows = append(rows, "", cardValue.Render("After delete:"))
		for _, p := range memberPaths {
			friendly := pathutil.FriendlyName(p)
			var remaining []string
			for _, g := range v.meta.ProjectGroups(p) {
				if g != name {
					remaining = append(remaining, g)
				}
			}
			var dest string
			if len(remaining) == 0 {
				dest = "→ root"
			} else {
				dest = "→ " + strings.Join(remaining, ", ")
			}
			rows = append(rows, cardValue.Render(fmt.Sprintf("  • %-*s  %s", maxName, friendly, dest)))
		}
	}
	rows = append(rows,
		"",
		cardValue.Render("The user-group definition will be removed."),
		cardValue.Render("Projects on disk and their transcripts are untouched."),
	)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmMoveCard() string {
	s := v.pendingMoveSession
	if s == nil {
		return "(no session pending)"
	}
	dest := v.pendingMoveDest
	newEncoded := mover.EncodeCwd(dest)
	rows := []string{
		cardWarn.Render("Confirm move"),
		labelLine("Session:", s.Title),
		labelLine("Source cwd:", pathutil.Display(s.Cwd)),
		labelLine("Destination:", pathutil.Display(dest)),
		labelLine("Transcript:", pathutil.Display(s.FilePath)),
		"",
		cardValue.Render("Will:"),
		cardValue.Render("  • Rewrite cwd field in every transcript entry"),
		cardValue.Render("  • Move JSONL to ~/.claude/projects/" + newEncoded + "/" + s.ID + ".jsonl"),
		cardValue.Render("  • Leave the source intact only if the rewrite fails"),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmConsolidateCard() string {
	p := v.pendingConsolidate
	if p == nil {
		return "(no consolidation pending)"
	}
	newEncoded := mover.EncodeCwd(p.target)
	srcEncoded := mover.EncodeCwd(p.source.Path)
	rows := []string{
		cardWarn.Render("Confirm consolidate"),
		labelLine("Source project:", pathutil.Display(p.source.Path)),
		labelLine("Target project:", pathutil.Display(p.target)),
		labelLine("Sessions to move:", fmt.Sprintf("%d", p.count)),
		"",
		cardValue.Render("Will:"),
		cardValue.Render(fmt.Sprintf("  • Move %d JSONL files to ~/.claude/projects/%s/", p.count, newEncoded)),
		cardValue.Render("  • Rewrite the cwd field of every transcript entry to the target"),
		cardValue.Render(fmt.Sprintf("  • Remove the source dir ~/.claude/projects/%s/ if it ends up empty", srcEncoded)),
		"",
		cardValue.Render("This is irreversible without :trash restore per session."),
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
			humanAge(timeNow().Sub(e.DeletedAt)))),
		"",
		cardValue.Render("Will restore to " + pathutil.Display(e.OriginalPath)),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) cardWidth() int {
	if v.width <= 0 {
		return 90
	}
	w := v.width - 4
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
		height = v.tableViewportHeight()
	}
	var cols []table.Column
	var rows []table.Row
	switch v.mode {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate, modeNew:
		cols = groupColumns(v.width)
		rows = v.groupRows()
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		cols = detailColumns(v.width)
		if v.selected != nil {
			rows = detailRows(v.selected.Sessions)
		}
	case modeTrash, modeConfirmRestore:
		cols = trashColumns(v.width)
		rows = v.trashRows()
	case modeRoadmap:
		cols = roadmapColumns(v.width)
		rows = v.roadmapRows()
	case modeMove, modeConfirmMove:
		cols = moveColumns(v.width)
		rows = v.moveRows()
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
		// Same layout — keep the existing table.Model (and its cursor)
		// and just refresh columns (widths may have changed on resize),
		// rows, and the viewport height.
		v.table.SetColumns(cols)
		v.table.SetRows(rows)
		v.table.SetHeight(height)
	}
	v.lastBuiltMode = v.mode
	v.restoreCursor()
}

func columnLayoutKey(m viewMode) int {
	switch m {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate, modeNew:
		return 1
	case modeDetail, modeDescribeSession, modeConfirmDelete:
		return 2
	case modeTrash, modeConfirmRestore:
		return 3
	case modeMove, modeConfirmMove:
		return 4
	case modeRoadmap:
		return 5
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
		if idx >= 0 && idx < len(v.displayRows) {
			dr := v.displayRows[idx]
			if dr.kind == rowUserGroup {
				v.cursorUserGroup = dr.userGroup.Name
				v.cursorGroupPath = ""
			} else if dr.kind == rowAutoGroup {
				v.cursorGroupPath = dr.autoGroup.Path
				v.cursorUserGroup = ""
			}
		}
	case modeDetail:
		if v.selected != nil && idx < len(v.selected.Sessions) {
			v.cursorSessionID = v.selected.Sessions[idx].ID
		}
	case modeTrash:
		if idx < len(v.trashEntries) {
			v.cursorTrashID = v.trashEntries[idx].SessionID
		}
	case modeRoadmap:
		if idx >= 0 && idx < len(v.roadmapItems) {
			v.cursorRoadmapID = v.roadmapItems[idx].ID
		}
	case modeMove:
		if idx >= 0 && idx < len(v.moveRowItems) {
			if it := v.moveRowItems[idx]; it.kind == moveRowDir {
				v.cursorMoveName = it.entry.Name
			} else {
				v.cursorMoveName = ""
			}
		}
	}
}

func (v *SessionsView) restoreCursor() {
	switch v.mode {
	case modeGroups, modeDescribeGroup, modeConfirmGroupDelete, modeConfirmConsolidate:
		if v.cursorUserGroup != "" {
			for i, dr := range v.displayRows {
				if dr.kind == rowUserGroup && dr.userGroup.Name == v.cursorUserGroup {
					v.table.SetCursor(i)
					return
				}
			}
		}
		if v.cursorGroupPath == "" {
			return
		}
		for i, dr := range v.displayRows {
			if dr.kind == rowAutoGroup && dr.autoGroup.Path == v.cursorGroupPath {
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
	case modeRoadmap:
		if v.cursorRoadmapID == "" {
			return
		}
		for i, it := range v.roadmapItems {
			if it.ID == v.cursorRoadmapID {
				v.table.SetCursor(i)
				return
			}
		}
	case modeMove, modeConfirmMove:
		if v.cursorMoveName == "" {
			v.table.SetCursor(0)
			return
		}
		for i, it := range v.moveRowItems {
			if it.kind == moveRowDir && it.entry.Name == v.cursorMoveName {
				v.table.SetCursor(i)
				return
			}
		}
		v.table.SetCursor(0)
	}
}

// shiftDigitIndex maps a US-keyboard shifted digit symbol to a 0-based
// starred-panel index. Returns -1 for non-matches (defensive — the
// caller already gates on the literal characters). On non-US layouts the
// Shift+N keystrokes may produce different symbols and won't reach the
// caller; users on those layouts need the `:` command instead until we
// add a layout-agnostic mapping (see BACKLOG.md).
func shiftDigitIndex(s string) int {
	const us = "!@#$%^&*("
	return strings.IndexByte(us, s[0])
}

// toggleStarOnCursor flips the star bit on the session under the cursor
// (in detail view) or the described session (in describe-session view).
func (v *SessionsView) toggleStarOnCursor() tea.Cmd {
	s := v.CursorSession()
	if s == nil {
		v.Warn("[s] needs a session row")
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	wasStarred := v.meta.IsStarred(s.ID)
	if err := v.meta.ToggleStar(s.ID); err != nil {
		v.Error("toggle star failed: " + err.Error())
		return nil
	}
	if wasStarred {
		v.Info("unstarred " + truncate(s.Title, 40))
	} else {
		v.Info("starred " + truncate(s.Title, 40))
	}
	v.refreshStarred()
	v.rebuildTable()
	return nil
}

// ToggleStarredVisible hides or shows the ★ Starred panel and persists
// the choice. Invoked from the `:starred` command. If no starred
// sessions exist the toggle still flips (so the panel reappears once
// the user adds one) but a hint toast tells them nothing will change
// visually until they star something.
func (v *SessionsView) ToggleStarredVisible() {
	if v.meta == nil {
		v.Error("no metadata store available")
		return
	}
	hidden, err := v.meta.ToggleStarredVisible()
	if err != nil {
		v.Error("save failed: " + err.Error())
		return
	}
	v.hideStarred = hidden
	if hidden {
		if len(v.starredSessions) > 0 {
			v.Info(fmt.Sprintf("starred panel hidden (★: %d in status bar)", len(v.starredSessions)))
		} else {
			v.Info("starred panel hidden")
		}
	} else {
		if len(v.starredSessions) > 0 {
			v.Info("starred panel visible")
		} else {
			v.Info("starred panel visible (no starred sessions yet — press [s] on a session)")
		}
	}
	v.rebuildTable()
}

// unstarStarredAt is the Shift+1..9 handler: removes the star from the
// Nth currently-visible starred session. Operates on the same ordered
// slice as resumeStarred so the numbering stays consistent. After
// unstarring, the panel re-derives and the rows shift up.
func (v *SessionsView) unstarStarredAt(idx int) tea.Cmd {
	if idx < 0 || idx >= len(v.starredSessions) {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	s := v.starredSessions[idx]
	if err := v.meta.ToggleStar(s.ID); err != nil {
		v.Error("unstar failed: " + err.Error())
		return nil
	}
	v.Info("unstarred " + truncate(s.Title, 40))
	v.refreshStarred()
	v.rebuildTable()
	return nil
}

// resumeStarred is the 1..9 hotkey handler in modeGroups: resumes the Nth
// starred session (sorted by recency). Refuses to resume live sessions,
// like the normal Enter path.
func (v *SessionsView) resumeStarred(idx int) tea.Cmd {
	if idx < 0 || idx >= len(v.starredSessions) {
		return nil
	}
	s := v.starredSessions[idx]
	if s.Live {
		v.Warn(fmt.Sprintf("session is live (pid %d) — refusing to resume", s.LivePID))
		return nil
	}
	cwd := s.Cwd
	if cwd == "" {
		cwd = s.ProjectDecoded
	}
	v.refreshing = true
	return tea.Batch(resumeCmd(v.cfg, cwd, s.ID), spinnerTickCmd())
}

// refreshStarred re-derives v.starredSessions from the current groups
// (cross-product against meta.StarredIDs). Called after each load and
// after toggleStar so the starred box reflects the latest state without
// a separate refresh cycle. Sorted by LastActivity desc; only the top
// starredVisible appear with hotkeys.
func (v *SessionsView) refreshStarred() {
	v.starredSessions = nil
	if v.meta == nil {
		return
	}
	ids := v.meta.StarredIDs()
	if len(ids) == 0 {
		return
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	for _, g := range v.groups {
		for _, s := range g.Sessions {
			if set[s.ID] {
				v.starredSessions = append(v.starredSessions, s)
			}
		}
	}
	sort.Slice(v.starredSessions, func(i, j int) bool {
		return v.starredSessions[i].LastActivity.After(v.starredSessions[j].LastActivity)
	})
}

// starredVisible caps how many starred rows render in the box (and how
// many get 1..N hotkeys). Beyond this, a "+N more" footer appears.
const starredVisible = 9

// scaleCols distributes the difference between the table interior width
// target and the sum of baseline column widths across a set of flexible
// columns (by index). When the terminal is wider than baseline, surplus
// is added; when narrower, flexible columns shrink down to their min.
func scaleCols(base []table.Column, target int, flexIdx []int, flexMin []int) []table.Column {
	out := append([]table.Column(nil), base...)
	if target <= 0 || len(flexIdx) == 0 {
		return out
	}
	baseline := 0
	for _, c := range base {
		baseline += c.Width
	}
	diff := target - baseline
	if diff > 0 {
		share := diff / len(flexIdx)
		remainder := diff - share*len(flexIdx)
		for i, idx := range flexIdx {
			add := share
			if i == len(flexIdx)-1 {
				add += remainder
			}
			out[idx].Width += add
		}
	} else if diff < 0 {
		need := -diff
		for i, idx := range flexIdx {
			if need <= 0 {
				break
			}
			room := out[idx].Width - flexMin[i]
			if room <= 0 {
				continue
			}
			cut := room
			if cut > need {
				cut = need
			}
			out[idx].Width -= cut
			need -= cut
		}
	}
	return out
}

// tableInterior returns the column-sum target so the table fits inside the
// body box at the current terminal width. Accounts for the body box border
// (2 chars) and bubbles/table's per-cell padding (2 chars × ncols).
func tableInterior(termWidth, ncols int) int {
	if termWidth <= 0 {
		return 0
	}
	return termWidth - 2 - 2*ncols
}

// groupColumns returns the column layout for the :sessions / groups view.
// PROJECT and WORKING DIR are flexible; numeric columns stay fixed.
func groupColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 4},
		{Title: "PROJECT", Width: 22},
		{Title: "WORKING DIR", Width: 40},
		{Title: "SESSIONS", Width: 11},
		{Title: "TURNS", Width: 8},
		{Title: "TOKENS", Width: 12},
		{Title: "LAST", Width: 10},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{1, 2}, []int{12, 15})
}

// buildDisplayRows assembles the groups-view list combining user-groups
// (with their member auto-groups indented underneath) and any auto-groups
// not in any user-group at the top level.
func (v *SessionsView) buildDisplayRows() []displayRow {
	if v.meta == nil {
		out := make([]displayRow, 0, len(v.groups))
		for i := range v.groups {
			out = append(out, displayRow{kind: rowAutoGroup, autoGroup: &v.groups[i]})
		}
		return out
	}

	pathToGroup := make(map[string]*domain.Group, len(v.groups))
	for i := range v.groups {
		pathToGroup[v.groups[i].Path] = &v.groups[i]
	}

	inUserGroup := make(map[string]bool)
	userGroupNames := v.meta.GroupNames()

	// Sort user-groups by LastActivity (newest first); empty groups go to bottom.
	type ugWithSort struct {
		name string
		agg  *userGroupAgg
	}
	var ugs []ugWithSort
	for _, name := range userGroupNames {
		var members []*domain.Group
		for _, path := range v.meta.ProjectsInGroup(name) {
			g, ok := pathToGroup[path]
			if !ok {
				continue // member exists in metadata but has no sessions yet
			}
			members = append(members, g)
			inUserGroup[path] = true
		}
		sort.Slice(members, func(i, j int) bool {
			return members[i].LastActivity.After(members[j].LastActivity)
		})
		agg := &userGroupAgg{Name: name, Members: members}
		for _, m := range members {
			agg.SessionsTot += len(m.Sessions)
			agg.LiveSessions += m.LiveSessions
			agg.TurnsTot += m.TotalTurns
			agg.TokensTot += m.TotalTokens
			if m.LastActivity.After(agg.LastActivity) {
				agg.LastActivity = m.LastActivity
			}
		}
		ugs = append(ugs, ugWithSort{name: name, agg: agg})
	}
	sort.SliceStable(ugs, func(i, j int) bool {
		ai := ugs[i].agg.LastActivity
		aj := ugs[j].agg.LastActivity
		if ai.IsZero() != aj.IsZero() {
			return !ai.IsZero()
		}
		return ai.After(aj)
	})

	var out []displayRow
	for _, u := range ugs {
		out = append(out, displayRow{kind: rowUserGroup, userGroup: u.agg})
		// Default state: collapsed. Members only render when the group has
		// been explicitly expanded by the user (Enter on the user-group row).
		if !v.expandedGroups[u.agg.Name] {
			continue
		}
		for _, m := range u.agg.Members {
			out = append(out, displayRow{kind: rowAutoGroup, autoGroup: m, indent: true})
		}
	}
	for i := range v.groups {
		if inUserGroup[v.groups[i].Path] {
			continue
		}
		out = append(out, displayRow{kind: rowAutoGroup, autoGroup: &v.groups[i]})
	}
	return out
}

func (v *SessionsView) groupRows() []table.Row {
	v.displayRows = v.buildDisplayRows()
	rows := make([]table.Row, 0, len(v.displayRows))
	for _, dr := range v.displayRows {
		switch dr.kind {
		case rowUserGroup:
			ug := dr.userGroup
			marker := "▶"
			projects := fmt.Sprintf("(%d projects, collapsed)", len(ug.Members))
			if v.expandedGroups[ug.Name] {
				marker = "▼"
				projects = fmt.Sprintf("(%d projects)", len(ug.Members))
			}
			sessions := fmt.Sprintf("%d", ug.SessionsTot)
			if ug.LiveSessions > 0 {
				sessions = fmt.Sprintf("%d/%d", ug.LiveSessions, ug.SessionsTot)
			}
			rows = append(rows, table.Row{
				marker,
				truncate(ug.Name, 21),
				truncate(projects, 39),
				sessions,
				fmt.Sprintf("%d", ug.TurnsTot),
				humanInt(ug.TokensTot),
				ageOrDash(ug.LastActivity),
			})
		case rowAutoGroup:
			g := dr.autoGroup
			indent := ""
			if dr.indent {
				indent = "  "
			}
			marker := " "
			if g.LiveSessions > 0 {
				marker = liveGlyph
			}
			sessions := fmt.Sprintf("%d", len(g.Sessions))
			if g.LiveSessions > 0 {
				sessions = fmt.Sprintf("%d/%d", g.LiveSessions, len(g.Sessions))
			}
			name := pathutil.FriendlyName(g.Path)
			if v.meta != nil {
				name = v.meta.DisplayName(g.Path, name)
			}
			rows = append(rows, table.Row{
				indent + marker,
				truncate(indent+name, 21),
				truncate(indent+pathutil.Display(g.Path), 39),
				indent + sessions,
				indent + fmt.Sprintf("%d", g.TotalTurns),
				indent + humanInt(g.TotalTokens),
				indent + humanAge(timeNow().Sub(g.LastActivity)),
			})
		}
	}
	return rows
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
	bannerHeight    = 7 // 5 content lines (title + 4 data) + 2 border lines
)

func (v *SessionsView) bannerVisible() bool {
	return v.width >= bannerMinWidth && v.height >= bannerMinHeight
}

// tableViewportHeight computes how many rows the table can use given the
// current terminal height, accounting for the banner (if visible), the
// mode-header line, the body box border, the optional toast line, the
// status bar, and the footer line.
func (v *SessionsView) tableViewportHeight() int {
	chrome := 6 // mode header + toast + status + footer + safety
	if v.bannerVisible() {
		chrome += bannerHeight
	}
	if v.shouldBoxBody() {
		chrome += 2 // body box top + bottom border
	}
	// Starred panel renders above the body in any listing mode (groups,
	// detail, trash) as long as the user hasn't hidden it. Each visible
	// row plus 2 border lines plus possible overflow footer count
	// against the available viewport height.
	if v.starredPanelMode() && !v.hideStarred && len(v.starredSessions) > 0 && v.width >= 60 {
		rows := len(v.starredSessions)
		if rows > starredVisible {
			rows = starredVisible + 1 // visible rows + overflow footer
		}
		chrome += rows + 2
	}
	return maxInt(5, v.height-chrome)
}

func ageOrDash(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return humanAge(timeNow().Sub(t))
}

func detailColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 2},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 28},
		{Title: "TITLE", Width: 32},
		{Title: "MODEL", Width: 16},
		{Title: "CTX", Width: 5},
		{Title: "TURNS", Width: 6},
		{Title: "TOKENS", Width: 10},
		{Title: "LAST", Width: 8},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{1, 2, 3}, []int{10, 15, 20})
}

func detailRows(ss []domain.SessionSummary) []table.Row {
	rows := make([]table.Row, 0, len(ss))
	for _, s := range ss {
		marker := idleGlyph
		if s.Live {
			marker = liveGlyph
		}
		ctx := "—"
		if s.ContextPct != nil {
			ctx = fmt.Sprintf("%.0f%%", *s.ContextPct)
		}
		rows = append(rows, table.Row{
			marker,
			truncate(pathutil.FriendlyName(s.DisplayPath()), 17),
			truncate(pathutil.Display(s.DisplayPath()), 27),
			truncate(s.Title, 31),
			truncate(shortModel(s.Model), 15),
			ctx,
			fmt.Sprintf("%d", s.Turns),
			humanInt(s.TotalTokens()),
			humanAge(timeNow().Sub(s.LastActivity)),
		})
	}
	return rows
}

func trashColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: "TITLE", Width: 38},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 30},
		{Title: "MODEL", Width: 18},
		{Title: "SIZE", Width: 9},
		{Title: "DELETED", Width: 8},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{0, 1, 2}, []int{20, 10, 15})
}

func moveColumns(termWidth int) []table.Column {
	// Account for the floating border + horizontal padding around the table
	// (2 border chars + 2 padding chars = 4) plus a small safety margin.
	w := termWidth - 8
	if w < 40 {
		w = 40
	}
	if w > 120 {
		w = 120
	}
	return []table.Column{
		{Title: "NAME", Width: w},
	}
}

func (v *SessionsView) moveRows() []table.Row {
	// Build the row model first (single source of truth shared with Enter
	// dispatch and cursor capture/restore), then derive the table rows.
	items := make([]moveRowItem, 0, len(v.moveEntries)+2)
	if _, ok := parentWithinHome(v.moveBrowserDir); ok {
		items = append(items, moveRowItem{kind: moveRowUp})
	}
	items = append(items, moveRowItem{kind: moveRowUseCurrent})
	for _, e := range v.moveEntries {
		items = append(items, moveRowItem{kind: moveRowDir, entry: e})
	}
	v.moveRowItems = items

	rows := make([]table.Row, 0, len(items))
	for _, it := range items {
		switch it.kind {
		case moveRowUp:
			rows = append(rows, table.Row{moveParentRow})
		case moveRowUseCurrent:
			rows = append(rows, table.Row{moveSelectCurrentRow})
		case moveRowDir:
			rows = append(rows, table.Row{it.entry.Name + "/"})
		}
	}
	return rows
}

// clampToHome keeps a picker start directory within the navigable zone.
// If dir is an ancestor of $HOME (e.g. /home, /), it's clamped down to
// $HOME so the picker never opens above the ceiling. Dirs inside home, or
// lateral to it (e.g. /opt/foo for an out-of-home project), are kept.
func clampToHome(dir string) string {
	home := pathutil.Home()
	if home == "" || dir == home {
		return dir
	}
	sep := string(filepath.Separator)
	if strings.HasPrefix(dir, home+sep) {
		return dir // inside home
	}
	if dir == sep || strings.HasPrefix(home, dir+sep) {
		return home // dir is an ancestor of home → clamp down
	}
	return dir // lateral / outside, leave it
}

// parentWithinHome returns the parent of dir and whether navigating to it
// is allowed. The picker is ceilinged at $HOME: you can walk up while
// strictly inside home, but home itself is the top. Dirs outside home
// (rare — a project under /opt, /srv) can't navigate up either, which
// keeps the picker scoped to the user's home tree.
func parentWithinHome(dir string) (string, bool) {
	home := pathutil.Home()
	if home == "" {
		parent := filepath.Dir(dir)
		return parent, parent != dir
	}
	if dir == home {
		return "", false
	}
	parent := filepath.Dir(dir)
	if parent == home || strings.HasPrefix(parent, home+string(filepath.Separator)) {
		return parent, true
	}
	return "", false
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
			humanAge(timeNow().Sub(e.DeletedAt)),
		})
	}
	return rows
}

// roadmapColumns lays out the :roadmap table. Flag + votes are
// narrow-fixed (4 + 5 chars), section is medium-fixed (22), and
// title/body absorb the rest via scaleCols.
func roadmapColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 2},     // flag glyph (⚑) or blank
		{Title: "▲", Width: 4},     // upvote count
		{Title: "SECTION", Width: 22},
		{Title: "TITLE", Width: 38},
		{Title: "DETAILS", Width: 60},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{3, 4}, []int{40, 60})
}

// roadmapRows materializes one row per parsed BACKLOG.md item. Flag
// state and vote count are looked up against the persisted metadata.
func (v *SessionsView) roadmapRows() []table.Row {
	rows := make([]table.Row, 0, len(v.roadmapItems))
	for _, it := range v.roadmapItems {
		var entry metadata.RoadmapEntry
		if v.meta != nil {
			entry = v.meta.Roadmap(it.ID)
		}
		flag := " "
		if entry.Flagged {
			flag = "⚑"
		}
		votes := ""
		if entry.Upvotes > 0 {
			votes = fmt.Sprintf("%d", entry.Upvotes)
		}
		rows = append(rows, table.Row{
			flag,
			votes,
			truncate(it.Section, 21),
			truncate(it.Title, 37),
			truncate(it.Body, 59),
		})
	}
	return rows
}

// sortRoadmap orders items by user priority: flagged first (sticks to
// the top so users see what they've earmarked), then by upvotes desc
// (most-voted next), then by section + title for stable display.
func (v *SessionsView) sortRoadmap(items []roadmap.Item) []roadmap.Item {
	out := make([]roadmap.Item, len(items))
	copy(out, items)
	if v.meta == nil {
		return out
	}
	sort.SliceStable(out, func(i, j int) bool {
		ei := v.meta.Roadmap(out[i].ID)
		ej := v.meta.Roadmap(out[j].ID)
		if ei.Flagged != ej.Flagged {
			return ei.Flagged
		}
		if ei.Upvotes != ej.Upvotes {
			return ei.Upvotes > ej.Upvotes
		}
		if out[i].Section != out[j].Section {
			return out[i].Section < out[j].Section
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// adjustRoadmapVote bumps the upvote count by delta on the cursor
// item and persists. After mutation we re-sort + rebuild so a
// flagged/most-voted item floats to the top in real time.
func (v *SessionsView) adjustRoadmapVote(delta int) tea.Cmd {
	it := v.CursorRoadmap()
	if it == nil {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	if err := v.meta.AdjustRoadmapUpvotes(it.ID, delta); err != nil {
		v.Error("vote failed: " + err.Error())
		return nil
	}
	v.roadmapItems = v.sortRoadmap(v.roadmapItems)
	v.rebuildTable()
	return nil
}

// toggleRoadmapFlag flips the flag bit on the cursor item. Flagged
// items stick to the top of the list (see sortRoadmap).
func (v *SessionsView) toggleRoadmapFlag() tea.Cmd {
	it := v.CursorRoadmap()
	if it == nil {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	if err := v.meta.ToggleRoadmapFlag(it.ID); err != nil {
		v.Error("flag failed: " + err.Error())
		return nil
	}
	v.roadmapItems = v.sortRoadmap(v.roadmapItems)
	v.rebuildTable()
	return nil
}

// CursorRoadmap returns the roadmap item currently under the cursor
// or nil when the view isn't in modeRoadmap. Used by key handlers
// (+/-/f) to identify the target item.
func (v *SessionsView) CursorRoadmap() *roadmap.Item {
	if v.mode != modeRoadmap {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.roadmapItems) {
		return nil
	}
	return &v.roadmapItems[idx]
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
		groups := domain.BuildGroups(sessions, pathutil.Home(), owner)
		return sessionsLoadedMsg{groups: groups}
	}
}

func loadTrashCmd() tea.Cmd {
	return func() tea.Msg {
		entries, err := trash.List()
		return trashLoadedMsg{entries: entries, err: err}
	}
}

func loadRoadmapCmd() tea.Cmd {
	return func() tea.Msg {
		path := roadmap.DefaultPath()
		items, err := roadmap.Load(path)
		return roadmapLoadedMsg{items: items, path: path, err: err}
	}
}

func loadMoveDirCmd(dir string) tea.Cmd {
	return func() tea.Msg {
		entries, err := listMoveDir(dir)
		return moveDirLoadedMsg{dir: dir, entries: entries, err: err}
	}
}

// listMoveDir returns the visible subdirectories of dir, sorted alphabetically.
// Hidden entries (starting with '.') are filtered out to keep the picker
// scoped to typical project locations.
func listMoveDir(dir string) ([]moveEntry, error) {
	rawEntries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var dirs []moveEntry
	for _, e := range rawEntries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirs = append(dirs, moveEntry{
			Name: e.Name(),
			Path: filepath.Join(dir, e.Name()),
		})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	return dirs, nil
}

func moveSessionCmd(s domain.SessionSummary, newCwd string) tea.Cmd {
	return func() tea.Msg {
		newPath, err := mover.Move(s, newCwd)
		return moveResultMsg{sessionID: s.ID, newPath: newPath, err: err}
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
		err := terminal.Spawn(cfg, cwd, sessionID, "")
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
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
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
