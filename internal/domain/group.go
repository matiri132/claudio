package domain

import (
	"path/filepath"
	"sort"
	"time"
)

type Group struct {
	Path          string
	Sessions      []SessionSummary
	LastActivity  time.Time
	TotalTokens   int
	TotalTurns    int
	LiveSessions  int
}

// BuildGroups clusters sessions by their shallowest ancestor that is itself a
// session path. Walking stops at home so home-rooted sessions don't pull
// everything into a single bucket. Groups by canonical Cwd when available,
// falling back to the lossy decoded project directory.
func BuildGroups(sessions []SessionSummary, home string) []Group {
	pathOf := func(s SessionSummary) string {
		if s.Cwd != "" {
			return s.Cwd
		}
		return s.ProjectDecoded
	}

	paths := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		paths[pathOf(s)] = true
	}

	groupKey := func(p string) string {
		candidate := p
		cur := p
		for {
			parent := filepath.Dir(cur)
			if parent == cur || parent == "/" || parent == home {
				break
			}
			if paths[parent] {
				candidate = parent
			}
			cur = parent
		}
		return candidate
	}

	bucket := make(map[string]*Group)
	for _, s := range sessions {
		k := groupKey(pathOf(s))
		g, ok := bucket[k]
		if !ok {
			g = &Group{Path: k}
			bucket[k] = g
		}
		g.Sessions = append(g.Sessions, s)
		g.TotalTokens += s.TotalTokens()
		g.TotalTurns += s.Turns
		if s.Live {
			g.LiveSessions++
		}
		if s.LastActivity.After(g.LastActivity) {
			g.LastActivity = s.LastActivity
		}
	}

	out := make([]Group, 0, len(bucket))
	for _, g := range bucket {
		sort.Slice(g.Sessions, func(i, j int) bool {
			// Live first, then by last activity.
			if g.Sessions[i].Live != g.Sessions[j].Live {
				return g.Sessions[i].Live
			}
			return g.Sessions[i].LastActivity.After(g.Sessions[j].LastActivity)
		})
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		// Groups with live sessions float to top, then by last activity.
		if (out[i].LiveSessions > 0) != (out[j].LiveSessions > 0) {
			return out[i].LiveSessions > 0
		}
		return out[i].LastActivity.After(out[j].LastActivity)
	})
	return out
}
