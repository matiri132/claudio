package tui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/launch"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Text fields of the :new wizard. The project name is one line at the
// footer prompt and scrolls sideways to keep the cursor on screen. The task
// of a new session and the description of a new project are free text in a
// card, wrapped to its width, so a long or pasted text stays readable. All
// of them take pastes, any Unicode letter and cursor movement.

// newTextMaxRows is the height of the free-text card when the screen has
// room for it; past that the text scrolls with the cursor.
const newTextMaxRows = 8

func newNameField() textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Focus()
	return ti
}

func newTextField() textarea.Model {
	ta := textarea.New()
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.MaxHeight = 0
	// Enter submits the step, so a line break takes alt+enter or ctrl+j.
	// A pasted text keeps its own line breaks.
	ta.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.Cursor.SetMode(cursor.CursorStatic)
	ta.Focus()
	return ta
}

// typingText reports whether a :new step is taking free text, so keys such
// as ':' belong to the text and not to claudio.
func (v *SessionsView) typingText() bool {
	if v.mode != modeNew {
		return false
	}
	return !v.newAskingType && !v.newAskingLocation && !v.newConfirmingOverwrite
}

// layoutNewFields sizes the fields to the screen. Called when a step starts,
// before every key and on resize.
func (v *SessionsView) layoutNewFields() {
	if v.width > 0 {
		label, help := v.newNamePrompt()
		w := v.width - lipgloss.Width(label) - lipgloss.Width(help) - 1
		if w < 10 {
			w = v.width - lipgloss.Width(label) - 1 // help line dropped, see HelpLine
		}
		v.newName.Width = maxInt(w, 1)
		v.newName.SetCursor(v.newName.Position()) // recompute the visible window
	}
	v.newText.SetWidth(v.cardWidth() - 4) // card padding
	_, h := v.FrameBodySize()
	v.newText.SetHeight(clampInt(h-6, 3, newTextMaxRows)) // card border, padding and title
}

// newNamePrompt is the label and key help of the name step.
func (v *SessionsView) newNamePrompt() (label, help string) {
	head := "[1/3] Project name (under " + pathutil.Display(v.newBase)
	if len(v.newInheritGroups) > 0 {
		head += ", group: " + strings.Join(v.newInheritGroups, ", ")
	}
	head += "): "
	label = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render(head)
	help = renderHelp("  •  [↵] next • [esc] cancel • [ctrl+d] change base")
	return label, help
}

// renderNewTextCard draws the free-text step: what is being asked and the
// field. Its keys are in the footer (HelpLine).
func (v *SessionsView) renderNewTextCard() string {
	var title string
	if v.newAskingTask {
		projName := "(unknown)"
		if v.newTargetProject != nil {
			projName = pathutil.FriendlyName(v.newTargetProject.Path)
		}
		title = `[1/1] Task for "` + projName + `" (optional, ↵ blank to skip)`
	} else {
		title = `[3/3] Describe the project (sent with /init for "` +
			strings.TrimSpace(v.newName.Value()) + `")`
	}
	rows := []string{
		lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220")).Render(title),
		"",
		v.newText.View(),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

// promptArgMax is the longest first message passed on the terminal's
// command line. A longer or multi-line one travels in a file that
// `claudio run` reads and deletes, as a handoff note does.
const promptArgMax = 1024

func newPromptDir() string { return filepath.Join(pathutil.CacheDir(), "new-prompts") }

// setFirstPrompt puts prompt in o, inline or through a file. It returns the
// file to remove if the session does not start, or "".
func setFirstPrompt(o *launch.Options, prompt string) (string, error) {
	if len(prompt) <= promptArgMax && !strings.Contains(prompt, "\n") {
		o.InitialPrompt = prompt
		return "", nil
	}
	dir := newPromptDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	file := filepath.Join(dir, o.NewSessionID+".txt")
	if err := os.WriteFile(file, []byte(prompt), 0o600); err != nil {
		return "", err
	}
	o.PromptFile = file
	return file, nil
}

func clampInt(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
