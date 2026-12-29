package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/commands"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/terminal"
)

// :cmd — saved shell commands. The overlay lists the ones offered in the
// directory of the project or session under the cursor; Enter runs one in
// a new terminal, e opens commands.toml in $EDITOR.

type commandsLoadedMsg struct {
	items []commands.Command
	err   error
}

type commandsOverlay struct {
	cfg    config.Config
	dir    string // where commands run and which project scope applies
	all    []commands.Command
	items  []commands.Command
	cursor int
	loaded bool
	err    error
}

// runSavedCommand opens the terminal. Replaced in tests.
var runSavedCommand = func(cfg config.Config, c commands.Command, dir string) error {
	return terminal.RunScript(cfg, commands.Script(c, dir))
}

func (o *commandsOverlay) Title() string {
	return ":cmd  ▸  " + pathutil.Display(o.dir)
}

func (o *commandsOverlay) Init() tea.Cmd {
	return func() tea.Msg {
		items, err := commands.Load()
		return commandsLoadedMsg{items: items, err: err}
	}
}

func (o *commandsOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	switch m := msg.(type) {
	case commandsLoadedMsg:
		o.loaded, o.all, o.err = true, m.items, m.err
		o.items = commands.For(o.all, o.dir)
		if o.cursor >= len(o.items) {
			o.cursor = maxInt(0, len(o.items)-1)
		}
	case tea.KeyMsg:
		switch m.String() {
		case "esc", "h", "q", "backspace":
			return nil, nil
		case "j", "down":
			if o.cursor < len(o.items)-1 {
				o.cursor++
			}
		case "k", "up":
			if o.cursor > 0 {
				o.cursor--
			}
		case "r":
			return o, o.Init()
		case "e":
			if err := commands.EnsureFile(); err != nil {
				return o, func() tea.Msg { return ResultMsg{Err: "commands: " + err.Error()} }
			}
			cmd, err := editorCommand(commands.Path())
			if err != nil {
				return o, func() tea.Msg {
					return ResultMsg{Warn: err.Error() + " — or edit " + pathutil.Display(commands.Path())}
				}
			}
			// Reload when the editor returns.
			return o, tea.Sequence(cmd, o.Init())
		case "enter", "l":
			if o.cursor < 0 || o.cursor >= len(o.items) {
				return o, nil
			}
			c, cfg, dir := o.items[o.cursor], o.cfg, o.dir
			return o, func() tea.Msg {
				if err := runSavedCommand(cfg, c, dir); err != nil {
					return ResultMsg{Err: "run: " + err.Error()}
				}
				return ResultMsg{Info: "running " + truncate(c.Name, 40) + " in a new terminal"}
			}
		}
	}
	return o, nil
}

func (o *commandsOverlay) View(width, height int) string {
	switch {
	case !o.loaded:
		return "  reading commands…"
	case o.err != nil:
		return "  " + o.err.Error() + "\n\n  press e to fix the file."
	}
	file := pathutil.Display(commands.Path())
	if len(o.items) == 0 {
		return "  no saved commands for this directory.\n\n" +
			"  press e to edit " + file + ", or add one from the command line:\n" +
			"    :cmd add <name> :: <command>        (for this project)\n" +
			"    :cmd add -g <name> :: <command>     (global)"
	}
	lines := []string{fmt.Sprintf("  %d commands  •  run in %s", len(o.items), pathutil.Display(o.dir)), ""}
	nameW := 0
	for _, c := range o.items {
		if n := len([]rune(c.Name)); n > nameW {
			nameW = n
		}
	}
	if nameW > 28 {
		nameW = 28
	}
	rows := maxInt(1, height-len(lines))
	first := 0
	if o.cursor >= rows {
		first = o.cursor - rows + 1
	}
	for i := first; i < len(o.items) && i < first+rows; i++ {
		c := o.items[i]
		pointer := "  "
		if i == o.cursor {
			pointer = "▸ "
		}
		scope := "project"
		if c.Global() {
			scope = "global "
		}
		left := pointer + scope + "  " + padRightVisual(truncate(c.Name, nameW), nameW) + "  "
		room := maxInt(10, width-len([]rune(left))-1)
		lines = append(lines, left+truncate(c.Run, room))
	}
	return strings.Join(lines, "\n")
}

func (o *commandsOverlay) HelpLine() string {
	return hintLine(ScopeCommands)
}

// commandScopeDir is the directory saved commands apply to: the session
// under the cursor, else the project, else none.
func commandScopeDir(a *App) string {
	if s := a.Sessions().CursorSession(); s != nil && s.DisplayPath() != "" {
		return s.DisplayPath()
	}
	if g := a.Sessions().CursorGroup(); g != nil {
		return g.Path
	}
	if g := a.Sessions().selected; g != nil {
		return g.Path
	}
	return ""
}

// parseCmdAdd reads "add [-g] <name> :: <command>".
func parseCmdAdd(rest string) (name, run string, global bool, err error) {
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "add"))
	if strings.HasPrefix(rest, "-g ") || rest == "-g" {
		global = true
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "-g"))
	}
	name, run, ok := strings.Cut(rest, "::")
	name, run = strings.TrimSpace(name), strings.TrimSpace(run)
	if !ok || name == "" || run == "" {
		return "", "", false, fmt.Errorf(":cmd add [-g] <name> :: <command>")
	}
	return name, run, global, nil
}

func init() {
	RegisterKeys(ScopeCommands,
		Binding{Keys: "↵", Hint: "run in a new terminal", Help: "run the command in a new terminal, in the project's folder"},
		Binding{Keys: "e", Hint: "edit commands.toml", Help: "open commands.toml in $EDITOR"},
		Binding{Keys: "r", Hint: "reload", Help: "read commands.toml again"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move"},
		Binding{Keys: "esc", Hint: "back", Help: "close"},
	)
	RegisterCommand(Command{
		Names: []string{"cmd", "commands"},
		Usage: ":cmd",
		Help:  "saved shell commands for this project (:cmd add [-g] <name> :: <command>)",
		Run: func(a *App, rest string) tea.Cmd {
			dir := commandScopeDir(a)
			if strings.HasPrefix(rest, "add") {
				name, run, global, err := parseCmdAdd(rest)
				if err != nil {
					a.Sessions().Warn(err.Error())
					return nil
				}
				c := commands.Command{Name: name, Run: run}
				if !global {
					if dir == "" {
						a.Sessions().Warn("no project under the cursor; use :cmd add -g for a global command")
						return nil
					}
					c.Project = dir
				}
				return func() tea.Msg {
					if err := commands.Add(c); err != nil {
						return ResultMsg{Err: "cmd add: " + err.Error()}
					}
					return ResultMsg{Info: "saved command " + truncate(name, 40)}
				}
			}
			if rest != "" {
				a.Sessions().Warn(":cmd  or  :cmd add [-g] <name> :: <command>")
				return nil
			}
			if dir == "" {
				dir = pathutil.Home()
			}
			return a.OpenOverlay(&commandsOverlay{cfg: a.Config(), dir: dir})
		},
	})
}
