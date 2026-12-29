package tui

import (
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tui/theme"
	"github.com/matiri132/claudio/internal/wm"
)

type App struct {
	sessions    *SessionsView
	overlay     Overlay
	commandMode bool
	command     textinput.Model // the line typed after ':'
}

// openCommand starts an empty command line.
func (a *App) openCommand() {
	a.commandMode = true
	a.command = lineField()
}

// setCommand replaces the command line, cursor at the end (completion).
func (a *App) setCommand(s string) {
	a.command.SetValue(s)
	a.command.CursorEnd()
}

// Sessions exposes the session list to registered commands (cursor
// session, toasts).
func (a *App) Sessions() *SessionsView { return a.sessions }

// Config returns the loaded configuration.
func (a *App) Config() config.Config { return a.sessions.cfg }

func New(cfg config.Config, meta *metadata.Store) *App {
	return &App{sessions: NewSessionsView(cfg, meta)}
}

// Init also titles claudio's terminal, so the boards feature can tell
// claudio's own window from other windows on a workspace.
func (a *App) Init() tea.Cmd {
	return tea.Batch(tea.SetWindowTitle(wm.HomeTitle), a.sessions.Init())
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m, ok := msg.(BoardMsg); ok {
		hook := boardHooks.Open
		switch m.Action {
		case "save":
			hook = boardHooks.ToggleSaved
		case "delete":
			hook = boardHooks.Delete
		}
		if hook == nil {
			a.sessions.Warn("boards are not available in this build")
			return a, nil
		}
		return a, hook(a, m.Board)
	}
	if m, ok := msg.(OpenMessageMsg); ok {
		return a, a.OpenOverlay(newMessageOverlay(m))
	}
	if a.commandMode {
		return a.updateCommand(msg)
	}
	if a.overlay != nil {
		return a.updateOverlay(msg)
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c":
			return a, tea.Quit
		case ":":
			if a.sessions.typingText() {
				break // a colon in a name, task, description or folder
			}
			a.openCommand()
			return a, nil
		}
		if c := lookupKey(k.String()); c != nil && a.sessions.AcceptsCommandKeys() {
			return a, c.Run(a, "")
		}
	}
	var cmd tea.Cmd
	a.sessions, cmd = a.sessions.Update(msg)
	return a, cmd
}

func (a *App) updateCommand(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		var cmd tea.Cmd
		a.sessions, cmd = a.sessions.Update(msg)
		return a, cmd
	}
	switch k.String() {
	case "ctrl+c":
		return a, tea.Quit
	case "esc":
		a.commandMode = false
		a.command.Reset()
		return a, nil
	case "enter":
		line := strings.TrimSpace(a.command.Value())
		a.commandMode = false
		a.command.Reset()
		return a, a.execCommand(line)
	case "backspace":
		if a.command.Value() == "" {
			a.commandMode = false
			return a, nil
		}
	case "tab":
		a.tryComplete()
		return a, nil
	}
	fitLine(&a.command, a.sessions.Width()-1) // after the ':'
	var cmd tea.Cmd
	a.command, cmd = a.command.Update(k)
	return a, cmd
}

// tryComplete advances the command buffer in response to Tab. Two kinds
// of completion are wired today:
//
//  1. `:group <verb> <partial...>` — longest-common-prefix against the
//     set of existing user-group names.
//  2. `:consolidate` (no arg yet) — suggest the cursor project's parent
//     directory, since the common use case is "merge a sub-dir project
//     into its parent". Displays as `~/...` when the parent lives under
//     home so the suggestion reads the way users typically write paths.
func (a *App) tryComplete() {
	type spec struct{ prefix string }
	prefixes := []spec{
		{"group add "},
		{"group rm "},
		{"group remove "},
		{"group delete "},
	}
	buf := a.command.Value()
	for _, s := range prefixes {
		if !strings.HasPrefix(buf, s.prefix) {
			continue
		}
		partial := buf[len(s.prefix):]
		names := a.sessions.GroupNames()
		var matches []string
		lower := strings.ToLower(partial)
		for _, n := range names {
			if strings.HasPrefix(strings.ToLower(n), lower) {
				matches = append(matches, n)
			}
		}
		if len(matches) == 0 {
			return
		}
		common := longestCommonPrefix(matches)
		if common == partial {
			return
		}
		a.setCommand(s.prefix + common)
		return
	}

	// :consolidate parent-suggestion. Fires only when the arg slot is
	// still empty — once the user starts typing an arg we don't
	// override it (they may know a target that isn't the parent).
	if buf == "consolidate" || buf == "consolidate " {
		g := a.sessions.CursorGroup()
		if g == nil || g.Path == "" {
			return
		}
		parent := filepath.Dir(g.Path)
		// No meaningful parent for `/` or single-segment paths;
		// skip rather than offering a useless completion.
		if parent == g.Path || parent == "." || parent == "/" {
			return
		}
		a.setCommand("consolidate " + pathutil.Display(parent))
		return
	}
}

func longestCommonPrefix(ss []string) string {
	if len(ss) == 0 {
		return ""
	}
	prefix := ss[0]
	for _, s := range ss[1:] {
		for !strings.HasPrefix(s, prefix) {
			if prefix == "" {
				return ""
			}
			prefix = prefix[:len(prefix)-1]
		}
	}
	return prefix
}

// execCommand dispatches a single typed command line ("verb arg arg ...").
// New commands plug in here.
func (a *App) execCommand(line string) tea.Cmd {
	if line == "" {
		return nil
	}
	parts := strings.Fields(line)
	verb := parts[0]
	args := parts[1:]
	switch verb {
	case "q", "quit", "exit":
		return tea.Quit
	case "rename":
		return a.cmdRename(line, args)
	case "delete", "del", "rm":
		return a.cmdDelete()
	case "trash":
		return a.sessions.OpenTrash()
	case "roadmap":
		return a.sessions.OpenRoadmap()
	case "move", "mv":
		return a.cmdMove()
	case "move-to", "moveto", "mt":
		return a.cmdMoveTo(line)
	case "consolidate":
		return a.cmdConsolidate(line)
	case "group":
		return a.cmdGroup(line)
	case "new", "n":
		return a.cmdNew(line)
	default:
		if c := lookupCommand(verb); c != nil {
			return c.Run(a, restOf(line))
		}
		a.sessions.Warn("unknown command: :" + verb)
		return nil
	}
}

// cmdGroup handles `:group <subverb> <name>` where <name> may contain spaces.
// We split off the verb manually rather than relying on strings.Fields so the
// full remaining text (group names like "Clientes Craftech") is preserved.
func (a *App) cmdGroup(line string) tea.Cmd {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "group"))
	if rest == "" {
		a.sessions.Warn(":group <create|add|rm> <name>")
		return nil
	}
	parts := strings.SplitN(rest, " ", 2)
	subVerb := parts[0]
	var name string
	if len(parts) == 2 {
		name = strings.TrimSpace(parts[1])
	}
	switch subVerb {
	case "create":
		if name == "" {
			a.sessions.Warn(":group create <name>")
			return nil
		}
		a.sessions.CreateUserGroup(name)
	case "add":
		if name == "" {
			a.sessions.Warn(":group add <name>  (tab completes existing groups)")
			return nil
		}
		a.sessions.AddCursorToGroup(name)
	case "rm", "remove":
		if name == "" {
			a.sessions.Warn(":group rm <name>")
			return nil
		}
		a.sessions.RemoveCursorFromGroup(name)
	case "delete", "del":
		if name == "" {
			a.sessions.Warn(":group delete <name>")
			return nil
		}
		a.sessions.RequestGroupDelete(name)
	default:
		a.sessions.Warn("unknown :group sub-command: " + subVerb)
	}
	return nil
}

func (a *App) cmdDelete() tea.Cmd {
	if err := a.sessions.RequestDelete(); err != nil {
		// Live-session refusals are warnings; missing-row is also a warning.
		a.sessions.Warn(err.Error())
	}
	return nil
}

func (a *App) cmdMove() tea.Cmd {
	cmd, err := a.sessions.RequestMove()
	if err != nil {
		a.sessions.Warn(err.Error())
		return nil
	}
	return cmd
}

// cmdMoveTo is the inline form of `:move`: skips the directory browser
// and routes the cursor session straight to the move-confirm card with
// the user-typed target. Single arg expected; `~/` and `..` are
// expanded by RequestMoveTo against the session's current cwd.
func (a *App) cmdMoveTo(line string) tea.Cmd {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "move-to"))
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "moveto"))
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "mt"))
	if rest == "" {
		a.sessions.Warn(":move-to <target-cwd>  (use :move for the directory browser)")
		return nil
	}
	cmd, err := a.sessions.RequestMoveTo(rest)
	if err != nil {
		a.sessions.Warn(err.Error())
	}
	return cmd
}

// cmdConsolidate operates at the group level: every session under the
// cursor group is moved to the typed target cwd, and the (now-empty)
// source project dir is removed. Useful when two auto-detected
// projects are the same logical project at different sub-paths.
func (a *App) cmdConsolidate(line string) tea.Cmd {
	rest := strings.TrimSpace(strings.TrimPrefix(line, "consolidate"))
	if rest == "" {
		a.sessions.Warn(":consolidate <target-cwd>  (cursor must be on a project row)")
		return nil
	}
	cmd, err := a.sessions.RequestConsolidate(rest)
	if err != nil {
		a.sessions.Warn(err.Error())
	}
	return cmd
}

// cmdNew accepts an optional inline name after the verb. Forms:
//
//	:new
//	:new my project
//	:n
//	:n my project
//
// Multi-word names are preserved verbatim (no Fields() splitting).
func (a *App) cmdNew(line string) tea.Cmd {
	parts := strings.SplitN(line, " ", 2)
	var name string
	if len(parts) > 1 {
		name = strings.TrimSpace(parts[1])
	}
	var err error
	if name == "" {
		err = a.sessions.RequestNew()
	} else {
		err = a.sessions.RequestNewNamed(name)
	}
	if err != nil {
		a.sessions.Warn(err.Error())
	}
	return nil
}

// cmdRename applies a display-name override to the group under the cursor.
// Takes the raw line so multi-word names ("Yalo Migration") are preserved
// instead of being collapsed to "Yalo Migration" via Fields() rejoin.
func (a *App) cmdRename(line string, args []string) tea.Cmd {
	g := a.sessions.CursorGroup()
	if g == nil {
		a.sessions.Warn(":rename only works on a project row in :sessions view")
		return nil
	}
	// Strip the verb from the original line to preserve internal spacing.
	rest := strings.TrimSpace(strings.TrimPrefix(line, "rename"))
	if rest == "" && len(args) == 0 {
		a.sessions.Warn(`:rename <name>  (use :rename "" to clear)`)
		return nil
	}
	if rest == `""` || rest == `''` {
		rest = ""
	}
	if err := a.sessions.RenameGroup(g.Path, rest); err != nil {
		a.sessions.Error("rename failed: " + err.Error())
		return nil
	}
	if rest == "" {
		a.sessions.Info("cleared override for " + g.Path)
	} else {
		a.sessions.Info("renamed " + g.Path + " → " + rest)
	}
	return nil
}

var commandPromptStyle = lipgloss.NewStyle().
	Foreground(theme.Prompt).
	Bold(true)

// footerText styles an overlay's footer. The built-in overlays draw theirs
// from the key registry, already styled; a plain one is drawn faint.
func footerText(s string) string {
	if ansi.Strip(s) != s {
		return s
	}
	return renderHelp(s)
}

func (a *App) View() string {
	var content, footer string
	if a.overlay != nil {
		w, h := a.sessions.FrameBodySize()
		content = a.sessions.FrameView(a.overlay.Title(), a.overlay.View(w, h))
		footer = footerText(a.overlay.HelpLine())
	} else {
		content = a.sessions.ContentView()
		footer = a.sessions.HelpLine()
	}
	footer = fitHints(footer, a.sessions.Width())
	if a.commandMode {
		footer = commandPromptStyle.Render(":") + a.command.View()
	}
	full := content + "\n" + footer
	// Clip every line to the current viewport width so narrow terminals
	// truncate horizontally instead of wrapping table rows to multiple lines.
	if w := a.sessions.Width(); w > 0 {
		full = ClipLinesToWidth(full, w)
	}
	return full
}
