package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/matiri132/claudio/internal/domain"
)

// padRightVisual / padLeftVisual pad s with spaces so its visual width
// (ANSI-aware via ansi.StringWidth) equals w. If s is already wider, it
// is truncated to w using ansi.Truncate so wide glyphs and styles don't
// desync alignment.
func padRightVisual(s string, w int) string {
	cur := ansi.StringWidth(s)
	if cur > w {
		return ansi.Truncate(s, w, "")
	}
	if cur == w {
		return s
	}
	return s + strings.Repeat(" ", w-cur)
}

func padLeftVisual(s string, w int) string {
	cur := ansi.StringWidth(s)
	if cur > w {
		return ansi.Truncate(s, w, "")
	}
	if cur == w {
		return s
	}
	return strings.Repeat(" ", w-cur) + s
}

func shortModel(m string) string {
	m = strings.TrimPrefix(m, "claude-")
	parts := strings.Split(m, "-")
	out := parts
	for i, p := range parts {
		if len(p) == 8 && isAllDigits(p) {
			out = parts[:i]
			break
		}
	}
	return strings.Join(out, "-")
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func findGroup(gs []domain.Group, path string) *domain.Group {
	for i := range gs {
		if gs[i].Path == path {
			return &gs[i]
		}
	}
	return nil
}

func findSession(ss []domain.SessionSummary, id string) *domain.SessionSummary {
	for i := range ss {
		if ss[i].ID == id {
			return &ss[i]
		}
	}
	return nil
}

func countSessions(gs []domain.Group) int {
	n := 0
	for _, g := range gs {
		n += len(g.Sessions)
	}
	return n
}

func countLive(gs []domain.Group) int {
	n := 0
	for _, g := range gs {
		n += g.LiveSessions
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func humanInt(n int) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1_000_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func humanAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
