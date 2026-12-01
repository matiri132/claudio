package tui

import (
	"sync"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/usage"
)

// Today's tokens in the banner: every token class of every assistant
// message written today, across all sessions and their subagents, counted
// once per message id.

var (
	usageScanner     *usage.Scanner
	usageScannerRoot string
	usageMu          sync.Mutex
	usageToday       usage.Totals
	usageTodayKnown  bool
)

func init() {
	// Piggy-backs on the session refresh, which runs off the UI goroutine.
	// The scanner only re-reads transcripts that changed since last time.
	RegisterSessionEnricher(func([]domain.SessionSummary) {
		root := claudefs.ProjectsRoot()
		usageMu.Lock()
		if usageScanner == nil || usageScannerRoot != root {
			usageScanner, usageScannerRoot = usage.NewScanner(root), root
		}
		sc := usageScanner
		usageMu.Unlock()

		totals, err := sc.Day(timeNow())
		usageMu.Lock()
		usageToday, usageTodayKnown = totals, err == nil
		usageMu.Unlock()
	})

	RegisterBannerMetric(func() (string, string) {
		usageMu.Lock()
		defer usageMu.Unlock()
		if !usageTodayKnown {
			return "Today:", "—"
		}
		return "Today:", humanInt(usageToday.Total()) + " tok"
	})
}
