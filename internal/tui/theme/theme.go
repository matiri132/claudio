// Package theme holds the colours of claudio's TUI. Every style in
// internal/tui takes its colours from here, so the look changes in one
// place. Values are xterm-256 codes; lipgloss degrades them on terminals
// with fewer colours and drops them when colour is off.
//
// Project and client colours are not here: they come from the user's
// configuration (internal/clients).
package theme

import "github.com/charmbracelet/lipgloss"

// Surfaces and text.
var (
	// Accent marks what has the user's attention: the header, titles and
	// the border of the focused panel.
	Accent = lipgloss.Color("212")
	// Text is the foreground of values.
	Text = lipgloss.Color("252")
	// Muted is for labels and secondary text.
	Muted = lipgloss.Color("245")
	// Stale is for values known to be old.
	Stale = lipgloss.Color("244")
	// Border is the frame of a panel without the focus and the rules of
	// tables.
	Border = lipgloss.Color("240")
	// Frame is the border of cards and boxes drawn over the list:
	// describe cards, confirmations, help.
	Frame = lipgloss.Color("57")
	// Picker is the frame of the directory browser.
	Picker = lipgloss.Color("87")
	// Prompt is for the command line, input labels and stars.
	Prompt = lipgloss.Color("220")
)

// The row or card under the cursor.
var (
	SelectedFg = lipgloss.Color("229")
	SelectedBg = lipgloss.Color("57")
	// DimSelectedBg is the cursor of a list without the focus.
	DimSelectedBg = lipgloss.Color("238")
)

// Session status.
var (
	NeedsYou = lipgloss.Color("214")
	Working  = lipgloss.Color("75")
	Done     = lipgloss.Color("114")
	Live     = lipgloss.Color("46")
	// Unseen tints a session that needs the user or finished its turn
	// until the user looks at it.
	Unseen = lipgloss.Color("236")
)

// Severity: gauges, toasts and keys that destroy something.
var (
	OK     = lipgloss.Color("46")
	Warn   = lipgloss.Color("214")
	Danger = lipgloss.Color("196")
)
