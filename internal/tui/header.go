package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/activity"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/statusline"
	"github.com/matiri132/claudio/internal/tui/theme"
)

// The header is the first line of every screen: where the user is, what
// waits for them and how much of the rate limits is used. It replaces the
// three-box banner, the breadcrumb line and the status bar.

var (
	headerNameStyle  = lipgloss.NewStyle().Bold(true).Foreground(theme.Accent)
	headerCrumbStyle = lipgloss.NewStyle().Foreground(theme.Accent)
	headerMuted      = lipgloss.NewStyle().Foreground(theme.Muted)
	gaugeEmptyStyle  = lipgloss.NewStyle().Foreground(theme.Border)
	pctOKStyle       = lipgloss.NewStyle().Foreground(theme.OK).Bold(true)
	pctWarnStyle     = lipgloss.NewStyle().Foreground(theme.Warn).Bold(true)
	pctCritStyle     = lipgloss.NewStyle().Foreground(theme.Danger).Bold(true)
	pctStaleStyle    = lipgloss.NewStyle().Foreground(theme.Stale)
)

// gaugeCells is the length of a rate-limit bar.
const gaugeCells = 10

// headerOpts is one way of drawing the header. renderTopBar tries them from
// the richest to the most compact and keeps the first that fits.
type headerOpts struct {
	resets  bool // time left until each limit resets
	metrics bool // registered header metrics (today's tokens)
	bars    bool // a bar beside each rate-limit percentage
	words   bool // "2 need you" instead of "! 2"
	gauges  bool // the rate limits at all
}

var headerVariants = []headerOpts{
	{resets: true, metrics: true, bars: true, words: true, gauges: true},
	{metrics: true, bars: true, words: true, gauges: true},
	{bars: true, words: true, gauges: true},
	{words: true, gauges: true},
	{gauges: true},
	{},
}

// renderTopBar draws the header for the given breadcrumb ("" on the home
// screen shows ":sessions").
func (v *SessionsView) renderTopBar(crumb string) string {
	limits := readLimits()
	var line string
	for _, o := range headerVariants {
		line = v.topBar(crumb, o, limits)
		if v.width <= 0 || lipgloss.Width(line) <= v.width {
			return line
		}
	}
	return line // App.View clips what still does not fit
}

func (v *SessionsView) topBar(crumb string, o headerOpts, limits rateLimits) string {
	left := headerNameStyle.Render("claudio")
	if crumb != "" {
		left += headerCrumbStyle.Render("  ▸  " + crumb)
	}
	if chips := v.headerChips(o.words); chips != "" {
		left += "   " + chips
	}
	var right []string
	if o.metrics {
		for _, fn := range headerMetrics {
			label, value := fn()
			right = append(right, headerMuted.Render(label)+" "+value)
		}
	}
	if o.gauges {
		right = append(right,
			limits.fiveHour.render("5h", o.bars, o.resets),
			limits.sevenDay.render("7d", o.bars, o.resets))
	}
	r := strings.Join(right, "   ")
	if r == "" {
		return left
	}
	gap := 3
	if v.width > 0 {
		gap = v.width - lipgloss.Width(left) - lipgloss.Width(r)
	}
	if gap < 3 {
		gap = 3 // too wide: the caller tries a smaller variant
	}
	return left + strings.Repeat(" ", gap) + r
}

// headerChips are the counts beside the breadcrumb: sessions waiting for
// the user, working and done; open sessions; what the current screen
// adds (trash size, folders) and the registered header parts.
func (v *SessionsView) headerChips(words bool) string {
	var chips []string
	switch v.mode {
	case modeTrash, modeConfirmRestore:
		chips = append(chips, faintStyle.Render(fmt.Sprintf("%d in trash", len(v.trashEntries))))
	case modeMove, modeConfirmMove:
		chips = append(chips, faintStyle.Render(fmt.Sprintf("%d dirs", len(v.moveEntries))))
	}
	c := countAttention(v.groups, v.unseen)
	if c.waiting > 0 {
		text := waitingGlyph + fmt.Sprintf(" %d", c.waiting)
		if words {
			text += map[bool]string{true: " needs you", false: " need you"}[c.waiting == 1]
		}
		chips = append(chips, waitingStyle.Render(text))
	}
	if c.working > 0 {
		text := workingGlyph + fmt.Sprintf(" %d", c.working)
		if words {
			text += " working"
		}
		chips = append(chips, workingStyle.Render(text))
	}
	if c.unseen > 0 {
		text := doneGlyph + fmt.Sprintf(" %d", c.unseen)
		if words {
			text += " unseen"
		}
		chips = append(chips, doneStyle.Render(text))
	}
	if words {
		chips = append(chips, faintStyle.Render(fmt.Sprintf("%d open · %d sessions", c.open, c.sessions)))
	}
	for _, fn := range headerParts {
		if part := fn(v.groups); part != "" {
			chips = append(chips, faintStyle.Render(part))
		}
	}
	if v.refreshing {
		chips = append(chips, lipgloss.NewStyle().Foreground(theme.Prompt).Render(spinnerFrames[v.spinnerFrame]))
	}
	return strings.Join(chips, "  ")
}

// attentionCounts are the counts of the header. unseen counts the
// sessions that finished their turn and the user did not look at yet;
// the ones waiting for an answer are in waiting.
type attentionCounts struct{ waiting, working, unseen, open, sessions int }

func countAttention(groups []domain.Group, unseen func(domain.SessionSummary) bool) attentionCounts {
	var c attentionCounts
	seen := map[string]bool{}
	for _, g := range groups {
		for _, s := range g.Sessions {
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			c.sessions++
			if activity.Open(s) {
				c.open++
			}
			switch s.Status {
			case domain.StatusWaiting:
				c.waiting++
			case domain.StatusWorking:
				c.working++
			case domain.StatusDone:
				if unseen(s) {
					c.unseen++
				}
			}
		}
	}
	return c
}

// limit is one rate-limit window as the status line cache reports it.
type limit struct {
	known    bool
	stale    bool
	pct      float64
	resetsAt int64
}

type rateLimits struct{ fiveHour, sevenDay limit }

// readLimits reads the newest status line cache. Only Claude's own numbers
// are shown: estimating from transcripts double-counted cache reads. A
// cache older than five minutes is drawn in the stale colour.
func readLimits() rateLimits {
	d, mtime, err := statusline.ReadLatest()
	if err != nil || d == nil {
		return rateLimits{}
	}
	stale := timeNow().Sub(mtime) > 5*time.Minute
	return rateLimits{
		fiveHour: limit{known: true, stale: stale, pct: d.RateLimits.FiveHour.UsedPercentage, resetsAt: d.RateLimits.FiveHour.ResetsAt},
		sevenDay: limit{known: true, stale: stale, pct: d.RateLimits.SevenDay.UsedPercentage, resetsAt: d.RateLimits.SevenDay.ResetsAt},
	}
}

// render draws "5h ━━━━━━──── 58% 2h10m": a bar in the colour of the
// severity (green below 50 %, amber below 80 %, red from there), the
// percentage and the time left until the window resets.
func (l limit) render(label string, bars, resets bool) string {
	if !l.known {
		return headerMuted.Render(label + " —")
	}
	style := pctStyle(l.pct, l.stale)
	out := headerMuted.Render(label) + " "
	if bars {
		filled := int(math.Round(math.Min(math.Max(l.pct, 0), 100) / 100 * gaugeCells))
		out += style.Render(strings.Repeat("━", filled)) +
			gaugeEmptyStyle.Render(strings.Repeat("─", gaugeCells-filled)) + " "
	}
	out += style.Render(fmt.Sprintf("%.0f%%", l.pct))
	if resets {
		if r := formatResetsIn(l.resetsAt); r != "" {
			out += " " + headerMuted.Render(r)
		}
	}
	return out
}

func pctStyle(pct float64, stale bool) lipgloss.Style {
	switch {
	case stale:
		return pctStaleStyle
	case pct < 50:
		return pctOKStyle
	case pct < 80:
		return pctWarnStyle
	default:
		return pctCritStyle
	}
}

// formatResetsIn renders the time until a rate-limit window resets as a
// short string ("4h32m", "3d12h", "45m"), or "" when the timestamp is
// missing or past.
func formatResetsIn(resetsAt int64) string {
	if resetsAt <= 0 {
		return ""
	}
	until := time.Until(time.Unix(resetsAt, 0))
	if until <= 0 {
		return ""
	}
	totalMin := int(until.Minutes())
	h := totalMin / 60
	m := totalMin % 60
	d := h / 24
	h = h % 24
	switch {
	case d > 0:
		return fmt.Sprintf("%dd%dh", d, h)
	case h > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	default:
		return fmt.Sprintf("%dm", m)
	}
}
