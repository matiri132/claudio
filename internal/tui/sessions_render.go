package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tui/theme"
)

func (v *SessionsView) ContentView() string {
	crumb, body := v.headerAndBody()
	// Modes that render a self-contained card (describe/confirm) shouldn't
	// also wrap in the outer body box — that would produce nested borders.
	if v.shouldBoxBody() {
		body = v.wrapBody(body)
	}
	parts := []string{v.renderTopBar(crumb), body}
	if toast := v.renderToast(); toast != "" {
		parts = append(parts, toast)
	}
	return strings.Join(parts, "\n")
}

// FrameView renders an overlay body inside the chrome of the main view:
// the header with "<title>" as breadcrumb, the body and the toast.
func (v *SessionsView) FrameView(title, body string) string {
	// Pad or cut the body to the available height so the footer stays on
	// the same row whatever the overlay draws.
	_, h := v.FrameBodySize()
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	parts := []string{v.renderTopBar(title), strings.Join(lines, "\n")}
	if toast := v.renderToast(); toast != "" {
		parts = append(parts, toast)
	}
	return strings.Join(parts, "\n")
}

// frameChrome is the number of rows around a body: header, toast and
// footer. The toast row is kept even when no toast is shown, so the body
// does not jump when one appears.
const frameChrome = 3

// FrameBodySize is the width and height available to an overlay body.
func (v *SessionsView) FrameBodySize() (width, height int) {
	return v.width, maxInt(3, v.height-frameChrome)
}

// AcceptsCommandKeys reports whether single-key command shortcuts apply:
// on the tree, while no filter is being typed, and on the project tables.
func (v *SessionsView) AcceptsCommandKeys() bool {
	return v.inList() && !(v.mode == modeGroups && v.filtering)
}

// ToggleHelp opens the help card, or closes it when it is on screen.
func (v *SessionsView) ToggleHelp() {
	if v.mode == modeHelp {
		v.mode = v.helpReturnTo
		return
	}
	v.helpReturnTo = v.mode
	v.helpOffset = 0
	v.mode = modeHelp
}

// shouldBoxBody reports whether the current mode renders a flat table body
// (and therefore benefits from an outer bordered box around it). Card-style
// modes already have their own borders so we leave them alone.
func (v *SessionsView) shouldBoxBody() bool {
	switch v.mode {
	case modeTrash, modeRoadmap:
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
	style := bodyBorderStyle.BorderForeground(theme.Accent)
	// lipgloss .Width(N) sets the FRAME width (everything inside the
	// border, padding included). The border itself adds 2 cells on top.
	// To land at exactly v.width visual columns we pass v.width-2.
	if v.width > 0 && v.width >= natural+2 {
		return style.Width(v.width - 2).Render(body)
	}
	return style.Render(body)
}

// Width exposes the current viewport width so App.View can clip the final
// composed output to fit narrow terminals without wrapping rows.
func (v *SessionsView) Width() int { return v.width }

// ClipLinesToWidth truncates each line of s to at most width visual columns,
// preserving ANSI escape sequences. This is the safety net that prevents
// long rows and boxes from wrapping when the terminal is narrower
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

func (v *SessionsView) renderToast() string {
	if v.currentToast == nil || time.Now().After(v.currentToast.Expiry) {
		return ""
	}
	var style lipgloss.Style
	switch v.currentToast.Kind {
	case toastError:
		style = lipgloss.NewStyle().Foreground(theme.Danger).Bold(true)
	case toastWarning:
		style = lipgloss.NewStyle().Foreground(theme.Warn).Bold(true)
	default:
		style = lipgloss.NewStyle().Foreground(theme.Muted)
	}
	return style.Render(v.currentToast.Text)
}

func (v *SessionsView) HelpLine() string {
	if v.mode == modeMove && v.moveCreateMode {
		return moveCreateLabel() + v.moveCreate.View()
	}
	if v.mode == modeNew {
		// Step 0: ambiguous `:new` — pick session-in-this-project vs
		// new-project. Only shown when cursor was on a project.
		if v.newAskingType {
			projName := "(unknown)"
			if v.newTargetProject != nil {
				projName = pathutil.FriendlyName(v.newTargetProject.Path)
			}
			head := lipgloss.NewStyle().Bold(true).Foreground(theme.Prompt).
				Render(fmt.Sprintf(`Create new:  [s] session in "%s"  •  [p] project  •  [esc] cancel`, projName))
			return head
		}
		// Free-text steps (the task of a new session, the description
		// of a new project) are typed in a card in the body; the footer
		// only reminds the keys.
		if v.newAskingTask || v.newAskingDescription {
			return renderHelp("[↵] launch • [alt+↵ / ctrl+j] new line • [⌫ empty] back • [esc] cancel")
		}
		// Step 4 (conditional): the target dir already exists with no
		// sessions. Asking the user whether to adopt it.
		if v.newConfirmingOverwrite {
			target := filepath.Join(v.newBase, strings.TrimSpace(v.newName.Value()))
			warn := lipgloss.NewStyle().Bold(true).Foreground(theme.Warn).
				Render(fmt.Sprintf("%s exists (no Claude sessions yet) — adopt it as a new project? ", pathutil.Display(target)))
			return warn + renderHelp("[y] yes • [n / esc] cancel")
		}
		// Step 2: name is set, asking y/n on the suggested base. Shows
		// the resolved target path so the user sees exactly what gets
		// created.
		if v.newAskingLocation {
			target := filepath.Join(v.newBase, strings.TrimSpace(v.newName.Value()))
			head := fmt.Sprintf("[2/3] Location: create %s", pathutil.Display(target))
			if len(v.newInheritGroups) > 0 {
				head += fmt.Sprintf(" (group: %s)", strings.Join(v.newInheritGroups, ", "))
			}
			head += "? "
			prompt := lipgloss.NewStyle().Bold(true).Foreground(theme.Prompt).Render(head)
			return prompt + renderHelp("[y / ↵] yes • [n] pick another location • [esc] cancel")
		}
		// Step 1 (default): typing the project name. Label is explicit
		// about what's being asked for so the prompt doesn't read as a
		// free-form command line. The field scrolls sideways (see
		// layoutNewFields); on a narrow screen the key help gives way.
		label, help := v.newNamePrompt()
		if v.width > 0 && lipgloss.Width(label)+v.newName.Width+1+lipgloss.Width(help) > v.width {
			help = ""
		}
		return label + v.newName.View() + help
	}
	lists := []Scope{ScopeLists, ScopeEverywhere}
	switch v.mode {
	case modeGroups:
		if v.filtering {
			return hintLine(ScopeFilter)
		}
		var skip []string
		if v.starredCount() == 0 {
			skip = append(skip, "pinned")
		}
		if !v.anyBoard() {
			skip = append(skip, "boards")
		}
		if v.filterText == "" {
			skip = append(skip, "filter")
		}
		r := v.treeCursor()
		if r != nil && r.Board != nil {
			return hints(append([]Scope{ScopeTreeBoard}, lists...), skip...)
		}
		if r == nil || r.Session == nil {
			skip = append(skip, "session")
		}
		return hints(append([]Scope{ScopeTree}, lists...), skip...)
	case modeProjects:
		var skip []string
		if v.starredCount() == 0 {
			skip = append(skip, "pinned")
		}
		return hints(append([]Scope{ScopeProjects}, lists...), skip...)
	case modeDetail:
		var skip []string
		if v.starredCount() == 0 {
			skip = append(skip, "pinned")
		}
		return hints(append([]Scope{ScopeSessions}, lists...), skip...)
	case modeDescribeGroup:
		return hints([]Scope{ScopeDescribe, ScopeEverywhere}, "session")
	case modeDescribeSession:
		return hints([]Scope{ScopeDescribe, ScopeEverywhere})
	case modeConfirmDelete, modeConfirmRestore, modeConfirmMove, modeConfirmConsolidate, modeConfirmGroupDelete:
		return hintLine(ScopeConfirm)
	case modeHelp:
		return hintLine(ScopeHelp)
	case modeTrash:
		return hints([]Scope{ScopeTrash, ScopeEverywhere})
	case modeRoadmap:
		return hints([]Scope{ScopeRoadmap, ScopeEverywhere})
	case modeMove:
		return hintLine(ScopeMove)
	}
	return ""
}

// headerAndBody returns the breadcrumb of the current mode, for the
// header, and its body.
func (v *SessionsView) headerAndBody() (string, string) {
	switch v.mode {
	case modeGroups:
		return ":sessions", v.renderTree()
	case modeProjects:
		return ":projects", v.renderProjectTable()
	case modeDetail:
		path := "(none)"
		if v.selected != nil {
			path = pathutil.Display(v.selected.Path)
		}
		return ":projects  ▸  " + path, v.renderProjectTable()
	case modeConfirmGroupDelete:
		return ":group delete  ▸  confirm", v.renderConfirmGroupDeleteCard()
	case modeDescribeGroup:
		return ":describe group", v.renderGroupCard()
	case modeDescribeSession:
		return ":describe session", v.renderSessionCard()
	case modeConfirmDelete:
		return ":delete (confirm)", v.renderConfirmDeleteCard()
	case modeTrash:
		return ":trash", v.table.View()
	case modeRoadmap:
		title := ":roadmap"
		if v.roadmapPath != "" {
			title += "  ▸  " + pathutil.Display(v.roadmapPath)
		}
		if len(v.roadmapItems) == 0 {
			body := "no items parsed from BACKLOG.md\n\nset $CLAUDIO_BACKLOG to override the lookup path, or place\nthe file next to the claudio binary."
			return title, body
		}
		return title, v.table.View()
	case modeConfirmRestore:
		return ":trash  ▸  restore (confirm)", v.renderConfirmRestoreCard()
	case modeMove:
		crumb := ":move  ▸  " + pathutil.Display(v.moveBrowserDir)
		var subtitle string
		switch {
		case v.moveSelectingNewBase:
			crumb = ":new  ▸  select base  ▸  " + pathutil.Display(v.moveBrowserDir)
			subtitle = faintStyle.Render(
				"picking base directory for new project — Enter on `[ use this directory ]` to confirm")
		case v.pendingMoveSession != nil:
			s := v.pendingMoveSession
			subtitle = faintStyle.Render(
				fmt.Sprintf("moving session %q (currently at %s)",
					truncate(displayTitle(*s), 50), pathutil.Display(s.Cwd)))
		}
		body := moveBorder.Render(v.table.View())
		if subtitle != "" {
			body = subtitle + "\n" + body
		}
		return crumb, body
	case modeConfirmMove:
		return ":move  ▸  confirm", v.renderConfirmMoveCard()
	case modeConfirmConsolidate:
		return ":consolidate  ▸  confirm", v.renderConfirmConsolidateCard()
	case modeHelp:
		return ":help", v.renderHelpCard()
	case modeNew:
		// Free text gets a card; the short prompts float in the footer
		// (HelpLine) over the groups view, like moveCreateMode's "new
		// folder" input.
		if v.newAskingTask || v.newAskingDescription {
			return ":new", v.renderNewTextCard()
		}
		if v.listMode == modeGroups {
			return ":new", v.renderTree()
		}
		return ":new", v.renderProjectTable()
	}
	return "", ""
}

func renderHelp(s string) string {
	return lipgloss.NewStyle().Faint(true).Render(s)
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
		labelLine("Title:", displayTitle(*s)),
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
	rows = append(rows, extraSessionCardLines(*s)...)
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

// helpRow is one key or command of the help card.
type helpRow struct {
	keys, text string
	danger     bool
}

// helpSection is one block of the help card.
type helpSection struct {
	title string
	rows  []helpRow
}

// helpSections is every scope of the key registry, then the commands.
func helpSections() []helpSection {
	var out []helpSection
	for _, sc := range helpScopes() {
		sec := helpSection{title: strings.ToUpper(string(sc))}
		for _, b := range Bindings(sc) {
			sec.rows = append(sec.rows, helpRow{b.Keys, b.helpText(), b.Danger})
		}
		out = append(out, sec)
	}
	cmds := helpSection{title: "COMMANDS"}
	for _, c := range commandHelpRows() {
		cmds.rows = append(cmds.rows, helpRow{keys: c.usage, text: c.help})
	}
	return append(out, cmds)
}

var (
	helpKeyStyle    = lipgloss.NewStyle().Foreground(theme.Prompt)
	helpDangerStyle = lipgloss.NewStyle().Foreground(theme.Danger)
	helpTitleStyle  = lipgloss.NewStyle().Foreground(theme.Muted).Bold(true)
)

// helpLine is one line of the help card and what it is, so a column
// break never leaves a title alone at the bottom or splits a wrapped row.
type helpLine struct {
	text string
	kind int // helpTitle, helpRowStart, helpRowMore or helpBlank
}

const (
	helpBlank = iota
	helpTitle
	helpRowStart
	helpRowMore
)

// lines draws the section for a column width: keys on the left, the text
// wrapped beside them. Keys wider than 3/8 of the column take a line of
// their own.
func (sec helpSection) lines(width int) []helpLine {
	keyW := 0
	for _, r := range sec.rows {
		keyW = max(keyW, lipgloss.Width(r.keys))
	}
	keyW = min(keyW, width*3/8)
	textW := max(width-keyW-2, 10)
	out := []helpLine{{helpTitleStyle.Render(sec.title), helpTitle}}
	for _, r := range sec.rows {
		keyStyle := helpKeyStyle
		if r.danger {
			keyStyle = helpDangerStyle
		}
		key := r.keys
		kind := helpRowStart
		if lipgloss.Width(key) > keyW {
			out = append(out, helpLine{keyStyle.Render(key), kind})
			key, kind = "", helpRowMore
		}
		for n, part := range strings.Split(ansi.Wordwrap(r.text, textW, ""), "\n") {
			k := ""
			if n == 0 {
				k = key
			}
			out = append(out, helpLine{keyStyle.Render(k) + strings.Repeat(" ", keyW-lipgloss.Width(k)+2) + cardValue.Render(part), kind})
			kind = helpRowMore
		}
	}
	return out
}

const (
	helpColMin = 44
	helpColGap = 4
)

// helpBodyLines lays the sections out in as many columns as the width
// takes. Lines flow from one column to the next, like a newspaper, so the
// columns end up about as tall as each other.
func helpBodyLines(inner int) []string {
	ncols := max(1, (inner+helpColGap)/(helpColMin+helpColGap))
	colW := (inner - helpColGap*(ncols-1)) / ncols
	var flat []helpLine
	for _, sec := range helpSections() {
		if len(flat) > 0 {
			flat = append(flat, helpLine{})
		}
		flat = append(flat, sec.lines(colW)...)
	}
	height := (len(flat) + ncols - 1) / ncols
	cols := make([][]helpLine, ncols)
	start := 0
	for c := range cols {
		for start < len(flat) && flat[start].kind == helpBlank {
			start++
		}
		end := len(flat)
		if c < ncols-1 {
			end = min(start+height, len(flat))
			// Do not end on a title, nor cut a wrapped row in two.
			for end > start+1 && end < len(flat) && (flat[end-1].kind == helpTitle || flat[end].kind == helpRowMore) {
				end--
			}
		}
		cols[c] = flat[start:end]
		start = end
	}
	rows := 0
	for _, col := range cols {
		rows = max(rows, len(col))
	}
	lines := make([]string, rows)
	for row := range lines {
		var sb strings.Builder
		for ci, col := range cols {
			cell := ""
			if row < len(col) {
				cell = col[row].text
			}
			sb.WriteString(cell)
			if ci < len(cols)-1 {
				sb.WriteString(strings.Repeat(" ", max(colW-lipgloss.Width(cell), 0)+helpColGap))
			}
		}
		lines[row] = strings.TrimRight(sb.String(), " ")
	}
	return lines
}

// helpCardChrome is what the card adds around its lines: borders, padding
// and the title with its margin.
const helpCardChrome = 6

// helpView is how many lines of the help fit on screen.
func (v *SessionsView) helpView() int {
	return max(v.height-frameChrome-helpCardChrome, 3)
}

// scrollHelp moves the help card for a key, and reports whether the key
// was a scrolling key.
func (v *SessionsView) scrollHelp(key string) bool {
	total := len(helpBodyLines(v.cardWidth() - 4))
	page := v.helpView()
	switch key {
	case "j", "down":
		v.helpOffset++
	case "k", "up":
		v.helpOffset--
	case "g", "home":
		v.helpOffset = 0
	case "G", "end":
		v.helpOffset = total
	case "pgdown", " ", "space", "ctrl+d", "ctrl+f":
		v.helpOffset += page
	case "pgup", "ctrl+u", "ctrl+b", "b":
		v.helpOffset -= page
	default:
		return false
	}
	v.helpOffset = min(max(v.helpOffset, 0), max(total-page, 0))
	return true
}

func (v *SessionsView) renderHelpCard() string {
	lines := helpBodyLines(v.cardWidth() - 4)
	page := v.helpView()
	v.helpOffset = min(max(v.helpOffset, 0), max(len(lines)-page, 0))
	head := "Help"
	if len(lines) > page {
		last := min(v.helpOffset+page, len(lines))
		head += fmt.Sprintf("   lines %d–%d of %d", v.helpOffset+1, last, len(lines))
		lines = lines[v.helpOffset:last]
	}
	return cardBorder.Width(v.cardWidth()).Render(cardTitle.Render(head) + "\n" + strings.Join(lines, "\n"))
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
