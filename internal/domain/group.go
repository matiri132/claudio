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
// session path. Walking stops at home, and at every folder in alsoStop, so
// home-rooted sessions don't pull everything into a single bucket. Groups
// by canonical Cwd when available, falling back to the lossy decoded
// project directory.
//
// owner (from metadata.Store.MemberOwners) overrides ancestry for paths the
// user explicitly adopted into another project: an owned path is routed to
// its owner and is removed from the set of absorbing ancestors. That second
// half matters — a parent dir with a session of its own would otherwise
// swallow every project underneath it, which is exactly what ancestry
// grouping gets wrong when unrelated repos share a parent. Pass nil for
// pure ancestry behavior.
func BuildGroups(sessions []SessionSummary, home string, owner map[string]string, alsoStop ...string) []Group {
	stop := map[string]bool{"/": true, home: true}
	for _, s := range alsoStop {
		if s != "" {
			stop[s] = true
		}
	}
	pathOf := func(s SessionSummary) string {
		if s.Cwd != "" {
			return s.Cwd
		}
		return s.ProjectDecoded
	}

	paths := make(map[string]bool, len(sessions))
	for _, s := range sessions {
		p := pathOf(s)
		if _, owned := owner[p]; owned {
			continue
		}
		paths[p] = true
	}

	groupKey := func(p string) string {
		if o, ok := owner[p]; ok {
			return o
		}
		candidate := p
		cur := p
		for {
			parent := filepath.Dir(cur)
			if parent == cur || stop[parent] {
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
