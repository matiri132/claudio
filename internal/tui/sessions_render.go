package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/statusline"
)

// asciiLogo is the small claudio banner shown in the top-right of the
// screen. 3 lines × 19 visible columns in box-drawing chars so CLAUDIO
// reads recognizably even at the tighter banner widths. Figlet Standard
// at 7 letters would be ~34 cols wide and not fit the 26-col content
// area of the right banner box at 100-col terminals.
const asciiLogo = `╭─╮╷  ╭─╮╷ ╷┌─╮╷╭─╮
│  │  ├─┤│ ││ │││ │
╰─╯╰─╴╵ ╵╰─╯└─╯╵╰─╯`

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
	if panels := v.mainPanelLines(); len(panels) > 0 {
		parts = append(parts, strings.Join(panels, "\n"))
	}
	parts = append(parts, header, body)
	if panel := v.renderActivity(); panel != "" {
		parts = append(parts, panel)
	}
	if toast := v.renderToast(); toast != "" {
		parts = append(parts, toast)
	}
	parts = append(parts, v.renderStatusBar())
	return strings.Join(parts, "\n")
}

// FrameView renders an overlay body inside the chrome of the main view:
// banner, a "claudio ▸ <title>" breadcrumb, the body, toast and status
// bar. The activity panel is left out so the overlay gets the height.
func (v *SessionsView) FrameView(title, body string) string {
	var parts []string
	if banner := v.renderBanner(); banner != "" {
		parts = append(parts, banner)
	}
	// Pad or cut the body to the available height so the status bar stays
	// on the same row whatever the overlay draws.
	_, h := v.FrameBodySize()
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	parts = append(parts, renderHeader("claudio  ▸  "+title), strings.Join(lines, "\n"))
	if toast := v.renderToast(); toast != "" {
		parts = append(parts, toast)
	}
	parts = append(parts, v.renderStatusBar())
	return strings.Join(parts, "\n")
}

// FrameBodySize is the width and height available to an overlay body.
func (v *SessionsView) FrameBodySize() (width, height int) {
	chrome := 4 // breadcrumb + toast + status bar + footer
	if v.bannerVisible() {
		chrome += bannerHeight()
	}
	return v.width, maxInt(3, v.height-chrome)
}

// AcceptsCommandKeys reports whether single-key command shortcuts apply:
// only in the project list and the session list, where no other input is
// in progress.
func (v *SessionsView) AcceptsCommandKeys() bool {
	return v.mode == modeGroups || v.mode == modeDetail
}

// ToggleHelp opens the help card, or closes it when it is on screen.
func (v *SessionsView) ToggleHelp() {
	if v.mode == modeHelp {
		v.mode = v.helpReturnTo
		return
	}
	v.helpReturnTo = v.mode
	v.mode = modeHelp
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
	for _, fn := range bannerMetrics {
		label, value := fn()
		metrics = append(metrics, metricLabelStyle.Render(fmt.Sprintf("%-9s", label))+" "+metricValueStyle.Render(value))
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
	// The three boxes share one height, that of the metrics box, so their
	// bottom borders line up whatever each one contains.
	rows := bannerHeight() - 2
	left := bannerBoxStyle.Width(leftW - 2).Height(rows).Render(strings.Join(metrics, "\n"))
	center := bannerBoxStyle.Width(centerW - 2).Height(rows).Render(strings.Join(cheats, "\n"))
	right := bannerBoxStyle.Width(rightW - 2).Height(rows).Render(strings.Join(logo, "\n"))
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
		for _, fn := range statusBarParts {
			if part := fn(v.groups); part != "" {
				text += " • " + part
			}
		}
	}
	base := lipgloss.NewStyle().Faint(true).Render(text)
	// When the user has hidden the activity panel but starred sessions
	// still exist, surface the count as a small chip — the only reminder
	// that ★-resume hotkeys won't fire until they `:activity` again.
	if v.hideActivity && v.starredCount() > 0 {
		chip := starHotkeyStyle.Render(fmt.Sprintf("★: %d", v.starredCount()))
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
			head := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).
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
			warn := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214")).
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
			prompt := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render(head)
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
	switch v.mode {
	case modeGroups:
		if v.activityFocus {
			boards := ""
			if v.anyBoard() {
				boards = " • [B] min/max boards"
			}
			if it := v.activityCursor(); it != nil && it.entry.Board != nil {
				save := " • [w] save"
				if it.entry.Board.Saved {
					save = " • [w] unsave"
				}
				return renderHelp("[↵] board list" + save + " • [D] close & delete • [M] message its sessions" + boards + " • [b] boards • [tab/esc] projects • [:] cmd • [←↓↑→/hjkl] nav")
			}
			return renderHelp("[↵] focus / resume • [M] message • [d] describe • [s] star" + boards + " • [1-9] resume ★ • [tab/esc] projects • [:] cmd • [←↓↑→/hjkl] nav")
		}
		if v.activityRows() > 0 {
			return renderHelp("[↵/l] open • [tab] activity • [d] describe • [1-9] resume ★ • [⇧1-9] unstar • [r] refresh • [:] cmd • [↑↓/jk] nav")
		}
		return renderHelp("[↵/l] open • [d] describe • [r] refresh • [:] cmd • [↑↓/jk] nav")
	case modeDetail:
		return renderHelp("[↵/l] resume • [d] describe • [s] star • [esc/h] back • [:] cmd")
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
					truncate(displayTitle(*s), 50), pathutil.Display(s.Cwd)))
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
		// Free text gets a card; the short prompts float in the footer
		// (HelpLine) over the groups view, like moveCreateMode's "new
		// folder" input.
		if v.newAskingTask || v.newAskingDescription {
			return renderHeader("claudio  ▸  :new"), v.renderNewTextCard()
		}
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
	}
	extraCmds, extraKeys := registeredHelpLines()
	rows = append(rows, extraCmds...)
	rows = append(rows,
		labelLine("  :q / :quit", "exit claudio"),
		"",
		cardValue.Render("KEYS"),
		labelLine("  ↵ / l", "open / drill in / toggle user-group"),
		labelLine("  esc / h", "back / cancel"),
		labelLine("  ↑↓ / jk", "navigate"),
		labelLine("  d", "describe selected"),
		labelLine("  Tab", "move between the projects and the activity panel"),
		labelLine("  B", "activity panel: minimize or expand every board"),
		labelLine("  M", "activity panel: message every open session of the board (or the session)"),
		labelLine("  w", "activity panel: save the board under the cursor so it stays listed, or unsave it"),
		labelLine("  D", "activity panel: close the windows of the board under the cursor and delete it, after asking"),
		labelLine("  s", "star / unstar session (session list, activity panel)"),
		labelLine("  1..9", "resume the starred session with that number (home)"),
		labelLine("  Shift+1..9", "unstar the starred session with that number (US layout)"),
		labelLine("  c", "create folder (in :move browser)"),
		labelLine("  r", "refresh"),
		labelLine("  :", "command mode"),
		labelLine("  Tab", "autocomplete in command mode"),
		labelLine("  ?", "this help"),
		labelLine("  Ctrl+C", "quit (safety)"),
	)
	rows = append(rows, extraKeys...)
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

func (v *SessionsView) bannerVisible() bool {
	return v.width >= bannerMinWidth && v.height >= bannerMinHeight
}
