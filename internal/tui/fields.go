package tui

import (
	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
)

// Text input in claudio goes through bubbles fields instead of hand-kept
// buffers: they take a paste whole (it arrives as one key with many runes),
// any Unicode letter, cursor movement and word deletion. A one-line field
// scrolls sideways to keep the cursor on screen; see fitLine.

// lineField is a focused one-line field with no prompt of its own; the
// caller draws the label.
func lineField() textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Focus()
	return ti
}

// fitLine makes ti scroll within width columns, the cursor cell included.
// Call it before handing the field a key, so the visible window follows the
// cursor.
func fitLine(ti *textinput.Model, width int) {
	if width <= 1 {
		ti.Width = 0 // unknown screen: no scrolling
		return
	}
	ti.Width = width - 1
	ti.SetCursor(ti.Position()) // recompute the visible window
}
