package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/conversation"
	"github.com/matiri132/claudio/internal/domain"
)

// :view — read a session's conversation without opening it. Read-only:
// to answer, resume the session. / searches what was said (tool commands
// and their output are skipped), n and N move between matches.

type viewLoadedMsg struct {
	sessionID string
	items     []conversation.Item
	err       error
}

type viewOverlay struct {
	session domain.SessionSummary
	items   []conversation.Item
	loaded  bool
	err     error

	showThinking bool
	lines        []conversation.Line
	linesWidth   int  // width the lines were rendered for; 0 = stale
	top          int  // index of the first visible line
	atEnd        bool // stick to the end until the user scrolls up
	bodyRows     int  // rows available for text at the last render

	searching bool            // typing a query
	input     textinput.Model // the query being typed
	query     string          // the active query
	matches   []int           // line indexes
	match     int             // index into matches, -1 when none selected
}

func newViewOverlay(s domain.SessionSummary) *viewOverlay {
	return &viewOverlay{session: s, atEnd: true, match: -1}
}

func (o *viewOverlay) Title() string {
	return ":view  ▸  " + truncate(displayTitle(o.session), 60)
}

func (o *viewOverlay) Init() tea.Cmd {
	id, path := o.session.ID, o.session.FilePath
	return func() tea.Msg {
		items, err := conversation.Load(path)
		return viewLoadedMsg{sessionID: id, items: items, err: err}
	}
}

func (o *viewOverlay) CapturingText() bool { return o.searching }

// reasoningCollapsed ends the status line while reasoning is hidden.
const reasoningCollapsed = "  •  reasoning collapsed"

// gutter is the two columns left of the text that mark the current match.
const viewGutter = 2

func (o *viewOverlay) ensureLines(width int) {
	if o.linesWidth == width && o.lines != nil {
		return
	}
	o.lines = conversation.Render(o.items, conversation.RenderOptions{
		Width:        maxInt(20, width-viewGutter),
		ShowThinking: o.showThinking,
	})
	o.linesWidth = width
	if o.query != "" && !o.searching {
		// Line indexes change with the width, so the matches are found
		// again; the selection is kept by position when possible.
		keep := o.match
		o.runSearch()
		if keep >= 0 && keep < len(o.matches) {
			o.match = keep
		}
	}
}

func (o *viewOverlay) maxTop() int { return maxInt(0, len(o.lines)-maxInt(1, o.bodyRows)) }

func (o *viewOverlay) scrollTo(top int) {
	if top < 0 {
		top = 0
	}
	if top > o.maxTop() {
		top = o.maxTop()
	}
	o.top = top
	o.atEnd = top == o.maxTop()
}

// showMatch scrolls so the selected match sits a third of the way down.
func (o *viewOverlay) showMatch() {
	if o.match < 0 || o.match >= len(o.matches) {
		return
	}
	o.scrollTo(o.matches[o.match] - o.bodyRows/3)
}

func (o *viewOverlay) runSearch() {
	o.matches = conversation.Search(o.lines, o.query)
	o.match = -1
	if len(o.matches) == 0 {
		return
	}
	// Start from the first match at or after the top of the screen, so a
	// search continues from where the reader is.
	o.match = 0
	for i, li := range o.matches {
		if li >= o.top {
			o.match = i
			break
		}
	}
	o.showMatch()
}

func (o *viewOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	switch m := msg.(type) {
	case viewLoadedMsg:
		if m.sessionID != o.session.ID {
			return o, nil
		}
		o.loaded, o.items, o.err = true, m.items, m.err
		o.linesWidth = 0
	case tea.KeyMsg:
		if o.searching {
			return o.updateSearchInput(m), nil
		}
		page := maxInt(1, o.bodyRows-2)
		switch m.String() {
		case "esc", "h", "q", "backspace":
			if o.query != "" {
				// First esc clears the search, the next one leaves.
				o.query, o.matches, o.match = "", nil, -1
				return o, nil
			}
			return nil, nil
		case "j", "down":
			o.scrollTo(o.top + 1)
		case "k", "up":
			o.scrollTo(o.top - 1)
		case "pgdown", "ctrl+d", "ctrl+f", " ", "space":
			o.scrollTo(o.top + page)
		case "pgup", "ctrl+u", "ctrl+b", "b":
			o.scrollTo(o.top - page)
		case "g", "home":
			o.scrollTo(0)
		case "G", "end":
			o.scrollTo(o.maxTop())
		case "t":
			o.showThinking = !o.showThinking
			o.linesWidth = 0
		case "r":
			o.loaded = false
			return o, o.Init()
		case "/":
			o.searching, o.input = true, lineField()
		case "n":
			if len(o.matches) > 0 {
				o.match = (o.match + 1) % len(o.matches)
				o.showMatch()
			}
		case "N":
			if len(o.matches) > 0 {
				o.match = (o.match - 1 + len(o.matches)) % len(o.matches)
				o.showMatch()
			}
		}
	}
	return o, nil
}

func (o *viewOverlay) updateSearchInput(k tea.KeyMsg) Overlay {
	switch k.Type {
	case tea.KeyEsc:
		o.searching, o.query, o.matches, o.match = false, "", nil, -1
		return o
	case tea.KeyEnter:
		o.searching = false
		o.query = strings.TrimSpace(o.input.Value())
		o.runSearch()
		return o
	case tea.KeyBackspace:
		if o.input.Value() == "" {
			o.searching = false
			return o
		}
	}
	o.input, _ = o.input.Update(k)
	return o
}

func (o *viewOverlay) View(width, height int) string {
	switch {
	case !o.loaded:
		return "  reading transcript…"
	case o.err != nil:
		return "  could not read the transcript: " + o.err.Error()
	case len(o.items) == 0:
		return "  this session has no conversation yet."
	}
	o.bodyRows = maxInt(1, height-2) // status line + blank
	o.ensureLines(width)
	if o.atEnd {
		o.top = o.maxTop()
	} else if o.top > o.maxTop() {
		o.top = o.maxTop()
	}

	end := o.top + o.bodyRows
	if end > len(o.lines) {
		end = len(o.lines)
	}
	status := fmt.Sprintf("  lines %d–%d of %d", o.top+1, end, len(o.lines))
	switch {
	case o.searching:
		status += "  •  search: "
		room := width - lipgloss.Width(status)
		if !o.showThinking {
			room -= lipgloss.Width(reasoningCollapsed)
		}
		fitLine(&o.input, room)
		status += o.input.View()
	case o.query != "" && len(o.matches) == 0:
		status += fmt.Sprintf("  •  no match for %q", o.query)
	case o.query != "":
		status += fmt.Sprintf("  •  match %d of %d for %q", o.match+1, len(o.matches), o.query)
	}
	if !o.showThinking {
		status += reasoningCollapsed
	}

	current := -1
	if o.match >= 0 && o.match < len(o.matches) {
		current = o.matches[o.match]
	}
	isMatch := make(map[int]bool, len(o.matches))
	for _, li := range o.matches {
		isMatch[li] = true
	}
	out := []string{status, ""}
	for i := o.top; i < end; i++ {
		gutter := "  "
		switch {
		case i == current:
			gutter = "» "
		case isMatch[i]:
			gutter = "· "
		}
		out = append(out, gutter+o.lines[i].Text)
	}
	return strings.Join(out, "\n")
}

func (o *viewOverlay) HelpLine() string {
	if o.searching {
		return hintLine(ScopeSearch)
	}
	return hintLine(ScopeView)
}

func init() {
	RegisterKeys(ScopeView,
		Binding{Keys: "/", Hint: "search", Help: "search what was said"},
		Binding{Keys: "n/N", Hint: "next/prev", Help: "next / previous match"},
		Binding{Keys: "t", Hint: "reasoning", Help: "expand or collapse Claude's reasoning"},
		Binding{Keys: "g/G", Hint: "top/end", Help: "top / end"},
		Binding{Keys: "space/b", Hint: "page", Help: "page down / up (also PgDn/PgUp, ctrl+d/ctrl+u)"},
		Binding{Keys: "↑↓/jk", Hint: "scroll", Help: "scroll"},
		Binding{Keys: "r", Help: "read the transcript again"},
		Binding{Keys: "esc", Hint: "back", Help: "close"},
	)
	RegisterKeys(ScopeSearch,
		Binding{Keys: "↵", Hint: "search", Help: "search"},
		Binding{Keys: "esc", Hint: "cancel", Help: "cancel the search"},
	)
	RegisterCommand(Command{
		Names:   []string{"view", "v"},
		Usage:   ":view",
		Help:    "read the conversation of the session under the cursor (read-only)",
		Key:     "v",
		KeyHelp: "read the conversation of the session",
		KeyHint: "read",
		Run: func(a *App, _ string) tea.Cmd {
			s := a.Sessions().CursorSession()
			if s == nil {
				a.Sessions().Warn(":view needs a session under the cursor (open a project first)")
				return nil
			}
			return a.OpenOverlay(newViewOverlay(*s))
		},
	})
}
