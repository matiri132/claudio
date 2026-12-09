package tui

import (
	"fmt"
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/tui/table"

	"github.com/matiri132/claudio/internal/metadata"
	"github.com/matiri132/claudio/internal/roadmap"
)

type roadmapLoadedMsg struct {
	items []roadmap.Item
	path  string
	err   error
}

// OpenRoadmap switches to the roadmap view and triggers a load of
// BACKLOG.md. The view is an interactive read of the canonical
// backlog file (resolved via roadmap.DefaultPath) — users can flag
// and upvote items, and the per-item state persists in projects.toml.
func (v *SessionsView) OpenRoadmap() tea.Cmd {
	v.mode = modeRoadmap
	v.cursorRoadmapID = ""
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadRoadmapCmd(), spinnerTickCmd())
}

// roadmapColumns lays out the :roadmap table. Flag + votes are
// narrow-fixed (4 + 5 chars), section is medium-fixed (22), and
// title/body absorb the rest via scaleCols.
func roadmapColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: " ", Width: 2}, // flag glyph (⚑) or blank
		{Title: "▲", Width: 4}, // upvote count
		{Title: "SECTION", Width: 22},
		{Title: "TITLE", Width: 38},
		{Title: "DETAILS", Width: 60},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{3, 4}, []int{40, 60})
}

// roadmapRows materializes one row per parsed BACKLOG.md item. Flag
// state and vote count are looked up against the persisted metadata.
func (v *SessionsView) roadmapRows() []table.Row {
	rows := make([]table.Row, 0, len(v.roadmapItems))
	for _, it := range v.roadmapItems {
		var entry metadata.RoadmapEntry
		if v.meta != nil {
			entry = v.meta.Roadmap(it.ID)
		}
		flag := " "
		if entry.Flagged {
			flag = "⚑"
		}
		votes := ""
		if entry.Upvotes > 0 {
			votes = fmt.Sprintf("%d", entry.Upvotes)
		}
		rows = append(rows, table.Row{
			flag,
			votes,
			truncate(it.Section, 21),
			truncate(it.Title, 37),
			truncate(it.Body, 59),
		})
	}
	return rows
}

// sortRoadmap orders items by user priority: flagged first (sticks to
// the top so users see what they've earmarked), then by upvotes desc
// (most-voted next), then by section + title for stable display.
func (v *SessionsView) sortRoadmap(items []roadmap.Item) []roadmap.Item {
	out := make([]roadmap.Item, len(items))
	copy(out, items)
	if v.meta == nil {
		return out
	}
	sort.SliceStable(out, func(i, j int) bool {
		ei := v.meta.Roadmap(out[i].ID)
		ej := v.meta.Roadmap(out[j].ID)
		if ei.Flagged != ej.Flagged {
			return ei.Flagged
		}
		if ei.Upvotes != ej.Upvotes {
			return ei.Upvotes > ej.Upvotes
		}
		if out[i].Section != out[j].Section {
			return out[i].Section < out[j].Section
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// adjustRoadmapVote bumps the upvote count by delta on the cursor
// item and persists. After mutation we re-sort + rebuild so a
// flagged/most-voted item floats to the top in real time.
func (v *SessionsView) adjustRoadmapVote(delta int) tea.Cmd {
	it := v.CursorRoadmap()
	if it == nil {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	if err := v.meta.AdjustRoadmapUpvotes(it.ID, delta); err != nil {
		v.Error("vote failed: " + err.Error())
		return nil
	}
	v.roadmapItems = v.sortRoadmap(v.roadmapItems)
	v.rebuildTable()
	return nil
}

// toggleRoadmapFlag flips the flag bit on the cursor item. Flagged
// items stick to the top of the list (see sortRoadmap).
func (v *SessionsView) toggleRoadmapFlag() tea.Cmd {
	it := v.CursorRoadmap()
	if it == nil {
		return nil
	}
	if v.meta == nil {
		v.Error("no metadata store available")
		return nil
	}
	if err := v.meta.ToggleRoadmapFlag(it.ID); err != nil {
		v.Error("flag failed: " + err.Error())
		return nil
	}
	v.roadmapItems = v.sortRoadmap(v.roadmapItems)
	v.rebuildTable()
	return nil
}

// CursorRoadmap returns the roadmap item currently under the cursor
// or nil when the view isn't in modeRoadmap. Used by key handlers
// (+/-/f) to identify the target item.
func (v *SessionsView) CursorRoadmap() *roadmap.Item {
	if v.mode != modeRoadmap {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.roadmapItems) {
		return nil
	}
	return &v.roadmapItems[idx]
}

func loadRoadmapCmd() tea.Cmd {
	return func() tea.Msg {
		path := roadmap.DefaultPath()
		items, err := roadmap.Load(path)
		return roadmapLoadedMsg{items: items, path: path, err: err}
	}
}
