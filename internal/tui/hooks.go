package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/domain"
)

// Extension points of the session list. A feature registers itself from an
// init() in its own file; the list, the describe card and the loader call
// the registered functions. This keeps features independent of each other
// and out of the files every other feature would also have to edit.

// SessionEnricher fills extra fields of the loaded sessions (status,
// custom title, tickets, ...) in place. It runs off the UI goroutine, once
// per refresh, after transcripts are parsed and live processes are marked.
type SessionEnricher func(sessions []domain.SessionSummary)

var sessionEnrichers []SessionEnricher

// RegisterSessionEnricher adds an enricher. Enrichers run in registration
// order and must tolerate missing data: a session without the extra
// information is left as it was.
func RegisterSessionEnricher(fn SessionEnricher) {
	sessionEnrichers = append(sessionEnrichers, fn)
}

func enrichSessions(sessions []domain.SessionSummary) {
	for _, fn := range sessionEnrichers {
		fn(sessions)
	}
}

// LoadedObserver is called on the UI goroutine every time a fresh set of
// sessions arrives. It must return quickly; work that touches the outside
// world goes in the returned command.
type LoadedObserver func(cfg config.Config, groups []domain.Group) tea.Cmd

var loadedObservers []LoadedObserver

// RegisterLoadedObserver adds an observer of session refreshes.
func RegisterLoadedObserver(fn LoadedObserver) {
	loadedObservers = append(loadedObservers, fn)
}

func runLoadedObservers(cfg config.Config, groups []domain.Group) tea.Cmd {
	var cmds []tea.Cmd
	for _, fn := range loadedObservers {
		if cmd := fn(cfg, groups); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Batch(cmds...)
}

// ResultMsg is what a feature's background command returns to report its
// outcome: a toast of the matching severity and, optionally, a reload of
// the session list. It saves every feature from adding its own message
// type to SessionsView.Update.
type ResultMsg struct {
	Info   string
	Warn   string
	Err    string
	Reload bool
}

// CardLine is one "Label:  value" row of a describe card.
type CardLine struct {
	Label string
	Value string
}

// SessionCardLines returns extra rows for the session describe card.
type SessionCardLines func(s domain.SessionSummary) []CardLine

var sessionCardLines []SessionCardLines

// RegisterSessionCardLines adds rows to the session describe card, after
// the built-in ones.
func RegisterSessionCardLines(fn SessionCardLines) {
	sessionCardLines = append(sessionCardLines, fn)
}

func extraSessionCardLines(s domain.SessionSummary) []string {
	var out []string
	for _, fn := range sessionCardLines {
		for _, l := range fn(s) {
			out = append(out, labelLine(l.Label, l.Value))
		}
	}
	return out
}

// sessionMarker returns the one-cell glyph in the first column of the
// session list. The status feature replaces it to show more than
// live / idle. It must return plain text: the table measures cells without
// understanding ANSI escapes.
var sessionMarker = func(s domain.SessionSummary) string {
	if s.Live {
		return liveGlyph
	}
	return idleGlyph
}

// groupMarker is the glyph of a project row in the project list. Like
// sessionMarker it must return plain text, one cell wide.
var groupMarker = func(g domain.Group) string {
	if g.LiveSessions > 0 {
		return liveGlyph
	}
	return " "
}

// statusBarParts add " • <text>" segments to the status bar of the list
// views. A part that returns "" is skipped.
var statusBarParts []func(groups []domain.Group) string

// RegisterStatusBarPart adds a segment to the status bar.
func RegisterStatusBarPart(fn func(groups []domain.Group) string) {
	statusBarParts = append(statusBarParts, fn)
}

// MainPanel draws a box between the banner and the project list, shown in
// the project list only. It returns the box's lines, borders included, for
// the given width, or nil to show nothing. It runs on every render and
// must only read values computed elsewhere.
type MainPanel func(width int) []string

var mainPanels []MainPanel

// RegisterMainPanel adds a panel above the project list.
func RegisterMainPanel(fn MainPanel) {
	mainPanels = append(mainPanels, fn)
}

// PanelsChangedMsg is returned by a feature whose panel may have changed
// height, so the list resizes the table to the room left.
type PanelsChangedMsg struct{}

// mainPanelMinHeight: below it the panels are hidden and the table keeps
// the room.
const mainPanelMinHeight = 30

func (v *SessionsView) mainPanelLines() []string {
	if v.mode != modeGroups || v.width < 60 || v.height < mainPanelMinHeight {
		return nil
	}
	var out []string
	for _, p := range mainPanels {
		out = append(out, p(v.width)...)
	}
	return out
}

// bannerMetrics are extra "Label: value" rows of the Claude box in the
// banner, after the built-in ones. They are called on every render, so
// they must only read values computed elsewhere.
var bannerMetrics []func() (label, value string)

// RegisterBannerMetric adds a row to the Claude box of the banner.
func RegisterBannerMetric(fn func() (label, value string)) {
	bannerMetrics = append(bannerMetrics, fn)
}

// bannerHeight is the number of screen rows the banner takes: the title,
// the four built-in metrics, the registered ones and the two borders.
func bannerHeight() int { return 7 + len(bannerMetrics) }

// displayTitle is the title shown for a session everywhere in the UI: the
// user's own title when there is one, otherwise the one Claude generated.
func displayTitle(s domain.SessionSummary) string {
	if s.CustomTitle != "" {
		return s.CustomTitle
	}
	return s.Title
}
