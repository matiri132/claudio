package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/mxchxdx/ctui/internal/config"
)

type App struct {
	sessions    *SessionsView
	commandMode bool
	commandBuf  string
}

func New(cfg config.Config) *App {
	return &App{sessions: NewSessionsView(cfg)}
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
		// non-key messages (refresh ticks, loaded data) still flow to subview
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
		cmd := strings.TrimSpace(a.commandBuf)
		a.commandMode = false
		a.commandBuf = ""
		return a, a.execCommand(cmd)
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

// execCommand dispatches a single typed command. Designed to be extended:
// add a case here for each new command (e.g. ":agents", ":usage").
func (a *App) execCommand(name string) tea.Cmd {
	switch name {
	case "":
		return nil
	case "q", "quit", "exit":
		return tea.Quit
	default:
		a.sessions.SetStatus("unknown command: :" + name)
		return nil
	}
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
