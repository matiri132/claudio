package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Project colours in the lists. Every project has a colour: its own, set
// with :color, or its client's. Resolution only reads the in-memory
// metadata and config, so it is cheap enough for every render.

// colorOf returns the client of a folder and the colour it is shown in.
// fallback is the project name, used as the client outside client roots.
func (v *SessionsView) colorOf(dir, fallback string) clients.Client {
	var chosen clients.Chosen
	if v.meta != nil {
		chosen = v.meta.ColorChoices()
	}
	return clients.Resolve(v.cfg.Clients, chosen, dir, fallback)
}

// colorName paints a name in a colour. The table truncates and pads
// coloured cells correctly (internal/tui/table), and the selected row
// drops the colour so it stays readable on the selection background.
// With no colour support (tests, NO_COLOR) the text comes back as is.
func colorName(name, hex string) string {
	if name == "" || hex == "" {
		return name
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render(name)
}

var colorSourceText = map[string]string{
	"project": "project's own",
	"client":  "client's, set in claudio",
	"config":  "client's, from config.toml",
	"palette": "client's palette colour",
}

// colorTarget is the project :color acts on: the one under the cursor in
// the project list, or the one being browsed in the session list.
type colorTarget struct {
	path, project, client string
	current               clients.Client
}

func (v *SessionsView) colorTarget() (colorTarget, bool) {
	var path string
	switch {
	case v.mode == modeDetail && v.selected != nil:
		path = v.selected.Path
	default:
		g := v.CursorGroup()
		if g == nil {
			return colorTarget{}, false
		}
		path = g.Path
	}
	project := pathutil.FriendlyName(path)
	if v.meta != nil {
		project = v.meta.DisplayName(path, project)
	}
	c := v.colorOf(path, project)
	return colorTarget{path: path, project: project, client: c.Name, current: c}, true
}

// setColor stores a colour for the project or its whole client ("" resets)
// and says what changed. It runs on the UI goroutine, like every other
// metadata change, because the lists read the same store while drawing.
func (v *SessionsView) setColor(t colorTarget, forClient bool, color string) tea.Cmd {
	if v.meta == nil {
		return func() tea.Msg { return ResultMsg{Err: "color: no metadata store"} }
	}
	var err error
	var what string
	if forClient {
		err = v.meta.SetClientColor(t.client, color)
		what = "client " + t.client
	} else {
		err = v.meta.SetProjectColor(t.path, color)
		what = "project " + t.project
	}
	if err != nil {
		return func() tea.Msg { return ResultMsg{Err: "color: " + err.Error()} }
	}
	msg := what + " is now " + color
	if color == "" {
		msg = what + " back to "
		if forClient {
			msg += "its palette colour"
		} else {
			msg += "its client's colour"
		}
	}
	v.rebuildTable()
	return func() tea.Msg { return ResultMsg{Info: msg, Reload: true} }
}

// colorPicker lists the palette for the project under the cursor.
type colorPicker struct {
	v      *SessionsView
	target colorTarget
	cursor int
}

func (p *colorPicker) Title() string {
	return ":color  ▸  " + p.target.project + "  (client " + p.target.client + ")"
}

func (p *colorPicker) Init() tea.Cmd {
	for i, c := range clients.Palette {
		if c == p.target.current.Background {
			p.cursor = i
		}
	}
	return nil
}

func (p *colorPicker) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return p, nil
	}
	switch k.String() {
	case "esc", "q", "h", "backspace":
		return nil, nil
	case "j", "down":
		if p.cursor < len(clients.Palette)-1 {
			p.cursor++
		}
	case "k", "up":
		if p.cursor > 0 {
			p.cursor--
		}
	case "enter", "l":
		return nil, p.v.setColor(p.target, false, clients.Palette[p.cursor])
	case "c":
		return nil, p.v.setColor(p.target, true, clients.Palette[p.cursor])
	case "r":
		return nil, p.v.setColor(p.target, false, "")
	}
	return p, nil
}

func (p *colorPicker) View(width, height int) string {
	cur := p.target.current
	lines := []string{
		"  current: " + colorName(cur.Background, cur.Background) + "  (" + colorSourceText[cur.Source] + ")",
		"",
	}
	for i, c := range clients.Palette {
		pointer := "  "
		if i == p.cursor {
			pointer = "▸ "
		}
		swatch := lipgloss.NewStyle().Background(lipgloss.Color(c)).Render("    ")
		mark := ""
		if c == cur.Background {
			mark = "  ← current"
		}
		lines = append(lines, pointer+swatch+"  "+colorName(fmt.Sprintf("%-7s %s", clients.PaletteNames[i], c), c)+mark)
	}
	lines = append(lines, "", "  any other colour:  :color #rrggbb   (:color client #rrggbb for the whole client)")
	return strings.Join(lines, "\n")
}

func (p *colorPicker) HelpLine() string {
	return hintLine(ScopeColors)
}

func init() {
	RegisterKeys(ScopeColors,
		Binding{Keys: "↵", Hint: "this project", Help: "give the colour to this project"},
		Binding{Keys: "c", Hint: "whole client", Help: "give the colour to every project of the client"},
		Binding{Keys: "r", Hint: "back to the client colour", Help: "the project takes its client's colour again"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move"},
		Binding{Keys: "esc", Hint: "cancel", Help: "close without changes"},
	)
	RegisterCommand(Command{
		Names: []string{"color", "colour"},
		Usage: ":color [#hex]",
		Help:  "pick the project colour (client #hex for the whole client, reset)",
		Run: func(a *App, rest string) tea.Cmd {
			v := a.Sessions()
			t, ok := v.colorTarget()
			if !ok {
				v.Warn(":color needs a project under the cursor")
				return nil
			}
			args := strings.Fields(rest)
			forClient := len(args) > 0 && args[0] == "client"
			if forClient {
				args = args[1:]
			}
			switch {
			case len(args) == 0 && !forClient:
				return a.OpenOverlay(&colorPicker{v: v, target: t})
			case len(args) == 1 && args[0] == "reset":
				return v.setColor(t, forClient, "")
			case len(args) == 1:
				if c, ok := clients.NormalizeColor(args[0]); ok {
					return v.setColor(t, forClient, c)
				}
			}
			v.Warn(":color  |  :color #rrggbb  |  :color reset  |  :color client #rrggbb  |  :color client reset")
			return nil
		},
	})
}
