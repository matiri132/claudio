package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mxchxdx/ctui/internal/config"
	"github.com/mxchxdx/ctui/internal/metadata"
)

type App struct {
	sessions    *SessionsView
	commandMode bool
	commandBuf  string
}

func New(cfg config.Config, meta *metadata.Store) *App {
	return &App{sessions: NewSessionsView(cfg, meta)}
}

func (a *App) Init() tea.Cmd {
	return a.sessions.Init()
}

func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if a.commandMode {
		return a.updateCommand(msg)
	}
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "ctrl+c":
			return a, tea.Quit
		case ":":
			a.commandMode = true
			a.commandBuf = ""
			return a, nil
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
		a.commandBuf = ""
		return a, nil
	case "enter":
		line := strings.TrimSpace(a.commandBuf)
		a.commandMode = false
		a.commandBuf = ""
		return a, a.execCommand(line)
	case "backspace":
		if a.commandBuf == "" {
			a.commandMode = false
			return a, nil
		}
		a.commandBuf = a.commandBuf[:len(a.commandBuf)-1]
		return a, nil
	case "space":
		a.commandBuf += " "
		return a, nil
	default:
		s := k.String()
		if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
			a.commandBuf += s
		}
		return a, nil
	}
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
	default:
		a.sessions.SetStatus("unknown command: :" + verb)
		return nil
	}
}

func (a *App) cmdDelete() tea.Cmd {
	if err := a.sessions.RequestDelete(); err != nil {
		a.sessions.SetStatus(err.Error())
	}
	return nil
}

// cmdRename applies a display-name override to the group under the cursor.
// Takes the raw line so multi-word names ("Yalo Migration") are preserved
// instead of being collapsed to "Yalo Migration" via Fields() rejoin.
func (a *App) cmdRename(line string, args []string) tea.Cmd {
	g := a.sessions.CursorGroup()
	if g == nil {
		a.sessions.SetStatus(":rename only works on a project row in :sessions view")
		return nil
	}
	// Strip the verb from the original line to preserve internal spacing.
	rest := strings.TrimSpace(strings.TrimPrefix(line, "rename"))
	if rest == "" && len(args) == 0 {
		a.sessions.SetStatus(":rename <name>  (use empty arg via :rename \"\" to clear)")
		return nil
	}
	// Allow `:rename ""` to clear the override.
	if rest == `""` || rest == `''` {
		rest = ""
	}
	if err := a.sessions.RenameGroup(g.Path, rest); err != nil {
		a.sessions.SetStatus("rename failed: " + err.Error())
		return nil
	}
	if rest == "" {
		a.sessions.SetStatus("cleared override for " + g.Path)
	} else {
		a.sessions.SetStatus("renamed " + g.Path + " → " + rest)
	}
	return nil
}

var commandPromptStyle = lipgloss.NewStyle().
	Foreground(lipgloss.Color("220")).
	Bold(true)

func (a *App) View() string {
	content := a.sessions.ContentView()
	var footer string
	if a.commandMode {
		cursor := lipgloss.NewStyle().Reverse(true).Render(" ")
		footer = commandPromptStyle.Render(":") + a.commandBuf + cursor
	} else {
		footer = a.sessions.HelpLine()
	}
	return content + "\n" + footer
}
