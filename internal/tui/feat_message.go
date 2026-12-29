package tui

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/inbox"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/tui/theme"
)

// M in the activity panel: write one message and send it to every open
// session of a board, through each session's inbox socket (see
// internal/inbox). On a session card M takes the board that holds the
// session, or the session alone when no board does.

// OpenMessageMsg asks the App to open the message box. The panel cannot
// reach the App, so it returns this message, as it does for boards.
type OpenMessageMsg struct {
	Target     string // what the box says it writes to: "board api", a session title
	Board      bool   // Target is a board
	Recipients []domain.SessionSummary
	Closed     int // sessions of the board that are not running and do not get it
}

// sendMessage delivers text to one claude process. Replaced in tests.
var sendMessage = inbox.Send

// messageTarget works out who M writes to from the card under the cursor.
func (v *SessionsView) messageTarget() tea.Cmd {
	it := v.activityCursor()
	if it == nil {
		return nil
	}
	board := it.entry.Board
	if board == nil {
		board = v.panelBoardHolding(it.entry.Session.ID)
	}

	var msg OpenMessageMsg
	if board == nil {
		s := v.sessionByID(it.entry.Session.ID)
		if s == nil || !activity.Open(*s) {
			v.Info("this session is closed: M writes to open sessions (Enter resumes it)")
			return nil
		}
		msg = OpenMessageMsg{Target: truncate(displayTitle(*s), 50), Recipients: []domain.SessionSummary{*s}}
	} else {
		msg = v.boardRecipients(*board)
		if len(msg.Recipients) == 0 {
			v.Info("board " + board.Name + " has no open session to write to")
			return nil
		}
	}
	return func() tea.Msg { return msg }
}

// panelBoardHolding is the board of the panel that holds the session: an
// open one before the others.
func (v *SessionsView) panelBoardHolding(id string) *activity.Board {
	var found *activity.Board
	for pi := range v.activityProjects {
		for ei := range v.activityProjects[pi].Entries {
			b := v.activityProjects[pi].Entries[ei].Board
			if b == nil || !slices.Contains(b.SessionIDs, id) {
				continue
			}
			if b.State == "open" {
				return b
			}
			if found == nil {
				found = b
			}
		}
	}
	return found
}

// boardRecipients are the open sessions of a board.
func (v *SessionsView) boardRecipients(b activity.Board) OpenMessageMsg {
	msg := OpenMessageMsg{Target: "board " + b.Name, Board: true}
	seen := map[string]bool{}
	for _, id := range b.SessionIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		s := v.sessionByID(id)
		if s == nil || !activity.Open(*s) {
			msg.Closed++
			continue
		}
		msg.Recipients = append(msg.Recipients, *s)
	}
	sort.SliceStable(msg.Recipients, func(i, j int) bool {
		return msg.Recipients[i].LastActivity.After(msg.Recipients[j].LastActivity)
	})
	return msg
}

// sessionByID finds a loaded session, in its current state.
func (v *SessionsView) sessionByID(id string) *domain.SessionSummary {
	for gi := range v.groups {
		for si := range v.groups[gi].Sessions {
			if v.groups[gi].Sessions[si].ID == id {
				return &v.groups[gi].Sessions[si]
			}
		}
	}
	return nil
}

// messageOverlay is the box M opens.
type messageOverlay struct {
	msg  OpenMessageMsg
	text textarea.Model
}

func newMessageOverlay(m OpenMessageMsg) *messageOverlay {
	ta := newTextField()
	// Enter breaks the line here: the message is often a few lines long.
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("enter", "alt+enter", "ctrl+j"))
	ta.Placeholder = "message for every session above"
	return &messageOverlay{msg: m, text: ta}
}

func (o *messageOverlay) Title() string       { return "message ▸ " + o.msg.Target }
func (o *messageOverlay) Init() tea.Cmd       { return nil } // the cursor does not blink
func (o *messageOverlay) CapturingText() bool { return true }
func (o *messageOverlay) HelpLine() string {
	return hintLine(ScopeMessage)
}

func (o *messageOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok {
		switch k.String() {
		case "esc":
			return nil, nil
		case "ctrl+s":
			text := strings.TrimSpace(o.text.Value())
			if text == "" {
				return o, func() tea.Msg { return ResultMsg{Warn: "the message is empty"} }
			}
			return nil, sendMessagesCmd(o.msg, text)
		}
	}
	var cmd tea.Cmd
	o.text, cmd = o.text.Update(msg)
	return o, cmd
}

// messageNote says how the sessions take the message, from the docs of
// cross-session messaging.
var messageNote = []string{
	"Each Claude reads it as a message from another session: it cannot approve a",
	"permission prompt, and a /command in it arrives as text. A session busy on a",
	"turn queues it; one that skips permission prompts holds it for its user.",
}

func (o *messageOverlay) View(width, height int) string {
	n := len(o.msg.Recipients)
	head := "  To this session:"
	if o.msg.Board {
		head = fmt.Sprintf("  To the %s of %s:", plural(n, "open session", "open sessions"), o.msg.Target)
	}
	lines := []string{head}

	// The box and the note take the bottom; the list gets what is left.
	boxRows := min(newTextMaxRows, max(3, height-len(messageNote)-n-6))
	room := max(1, height-boxRows-len(messageNote)-6)
	shown := o.msg.Recipients
	if len(shown) > room {
		shown = shown[:room-1]
	}
	statusW := 0
	for _, s := range shown {
		statusW = max(statusW, lipgloss.Width(statusText(s)))
	}
	for _, s := range shown {
		st := statusText(s)
		lines = append(lines, "    "+st+strings.Repeat(" ", statusW-lipgloss.Width(st))+"  "+
			truncate(displayTitle(s), 50)+"  "+faintStyle.Render(pathutil.Display(s.DisplayPath())))
	}
	if rest := n - len(shown); rest > 0 {
		lines = append(lines, faintStyle.Render(fmt.Sprintf("    … and %d more", rest)))
	}
	if o.msg.Closed > 0 {
		lines = append(lines, faintStyle.Render("    "+plural(o.msg.Closed, "closed session of the board does not get it", "closed sessions of the board do not get it")))
	}

	inner := max(20, width-6)
	o.text.SetWidth(inner)
	o.text.SetHeight(boxRows)
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(theme.Accent).
		Padding(0, 1).Render(o.text.View())
	lines = append(lines, "")
	for _, l := range strings.Split(box, "\n") {
		lines = append(lines, "  "+l)
	}
	for _, l := range messageNote {
		lines = append(lines, faintStyle.Render("  "+l))
	}
	return strings.Join(lines, "\n")
}

// sendMessagesCmd sends text to every recipient at once and reports how it
// went.
func sendMessagesCmd(m OpenMessageMsg, text string) tea.Cmd {
	return func() tea.Msg {
		errs := make([]error, len(m.Recipients))
		var wg sync.WaitGroup
		for i, s := range m.Recipients {
			if s.LivePID <= 0 {
				errs[i] = errNoProcess
				continue
			}
			wg.Add(1)
			go func(i, pid int) {
				defer wg.Done()
				errs[i] = sendMessage(pid, text)
			}(i, s.LivePID)
		}
		wg.Wait()
		return messageResult(m, errs)
	}
}

var errNoProcess = errors.New("no claude process found")

// messageResult turns the outcome of each send into one toast.
func messageResult(m OpenMessageMsg, errs []error) ResultMsg {
	var failed []string
	sent := 0
	for i, err := range errs {
		if err == nil {
			sent++
			continue
		}
		why := err.Error()
		if errors.Is(err, inbox.ErrNoInbox) {
			why = "no inbox: needs claude 2.1.224 or later"
		}
		failed = append(failed, truncate(displayTitle(m.Recipients[i]), 30)+" ("+why+")")
	}
	n := len(m.Recipients)
	switch {
	case len(failed) == 0 && n == 1:
		return ResultMsg{Info: "message sent to " + m.Target}
	case len(failed) == 0:
		return ResultMsg{Info: fmt.Sprintf("message sent to the %d sessions of %s", n, m.Target)}
	case sent == 0:
		return ResultMsg{Err: "message not sent: " + strings.Join(failed, "; ")}
	}
	return ResultMsg{Warn: fmt.Sprintf("message sent to %d of %d sessions; not to %s", sent, n, strings.Join(failed, "; "))}
}

func init() {
	RegisterKeys(ScopeMessage,
		Binding{Keys: "ctrl+s", Hint: "send", Help: "send the message to every session listed"},
		Binding{Keys: "↵", Hint: "new line", Help: "new line"},
		Binding{Keys: "esc", Hint: "cancel", Help: "close without sending"},
	)
}
