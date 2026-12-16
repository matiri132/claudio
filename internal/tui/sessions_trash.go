package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/tui/table"

	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/trash"
)

type trashLoadedMsg struct {
	entries []trash.Entry
	err     error
}

type deleteResultMsg struct {
	sessionID string
	err       error
}

type restoreResultMsg struct {
	sessionID string
	destPath  string
	err       error
}

// RequestDelete validates the session under the cursor and opens the
// confirm-delete modal. Returns an error message suitable for the status
// line if the request is rejected (no cursor, live session, etc.).
func (v *SessionsView) RequestDelete() error {
	s := v.CursorSession()
	if s == nil {
		return fmt.Errorf(":delete needs a session row (in detail or describe view)")
	}
	if s.Live {
		return fmt.Errorf("session is live (pid %d) — refusing to delete", s.LivePID)
	}
	if v.mode == modeGroups {
		s = v.enterProjectOf(s) // asked from the activity panel
	}
	v.pendingDelete = s
	v.returnTo = modeDetail
	v.mode = modeConfirmDelete
	return nil
}

// OpenTrash switches to the trash view and triggers a load.
func (v *SessionsView) OpenTrash() tea.Cmd {
	v.mode = modeTrash
	v.rebuildTable()
	v.refreshing = true
	return tea.Batch(loadTrashCmd(), spinnerTickCmd())
}

func (v *SessionsView) requestRestore() tea.Cmd {
	if len(v.trashEntries) == 0 {
		return nil
	}
	idx := v.table.Cursor()
	if idx < 0 || idx >= len(v.trashEntries) {
		return nil
	}
	v.pendingRestore = &v.trashEntries[idx]
	v.returnTo = modeTrash
	v.mode = modeConfirmRestore
	return nil
}

func (v *SessionsView) renderConfirmDeleteCard() string {
	s := v.pendingDelete
	if s == nil {
		return "(no session pending)"
	}
	dest := pathutil.Display(trash.Root() + "/" + s.ID + "/")
	rows := []string{
		cardWarn.Render("Confirm delete"),
		labelLine("Session:", displayTitle(*s)),
		labelLine("Working Dir:", s.DisplayPath()),
		labelLine("Turns:", fmt.Sprintf("%d", s.Turns)),
		labelLine("Tokens:", humanInt(s.TotalTokens())),
		labelLine("Size:", humanBytes(s.SizeBytes)),
		"",
		cardValue.Render("Will move (gzipped) to " + dest),
		cardValue.Render("Recoverable from :trash"),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func (v *SessionsView) renderConfirmRestoreCard() string {
	e := v.pendingRestore
	if e == nil {
		return "(no entry pending)"
	}
	rows := []string{
		cardTitle.Render("Confirm restore"),
		labelLine("Session:", e.Title),
		labelLine("Working Dir:", pathutil.Display(e.Cwd)),
		labelLine("Model:", emptyDash(e.Model)),
		labelLine("Turns:", fmt.Sprintf("%d", e.Turns)),
		labelLine("Size:", humanBytes(e.SizeBytes)),
		labelLine("Deleted:", fmt.Sprintf("%s (%s ago)",
			e.DeletedAt.Format("2006-01-02 15:04:05"),
			humanAge(timeNow().Sub(e.DeletedAt)))),
		"",
		cardValue.Render("Will restore to " + pathutil.Display(e.OriginalPath)),
	}
	return cardBorder.Width(v.cardWidth()).Render(strings.Join(rows, "\n"))
}

func trashColumns(termWidth int) []table.Column {
	base := []table.Column{
		{Title: "TITLE", Width: 38},
		{Title: "PROJECT", Width: 18},
		{Title: "WORKING DIR", Width: 30},
		{Title: "MODEL", Width: 18},
		{Title: "SIZE", Width: 9},
		{Title: "DELETED", Width: 8},
	}
	return scaleCols(base, tableInterior(termWidth, len(base)), []int{0, 1, 2}, []int{20, 10, 15})
}

func (v *SessionsView) trashRows() []table.Row {
	rows := make([]table.Row, 0, len(v.trashEntries))
	for _, e := range v.trashEntries {
		rows = append(rows, table.Row{
			truncate(e.Title, 37),
			truncate(pathutil.FriendlyName(e.Cwd), 17),
			truncate(pathutil.Display(e.Cwd), 29),
			truncate(shortModel(e.Model), 17),
			humanBytes(e.SizeBytes),
			humanAge(timeNow().Sub(e.DeletedAt)),
		})
	}
	return rows
}

func loadTrashCmd() tea.Cmd {
	return func() tea.Msg {
		entries, err := trash.List()
		return trashLoadedMsg{entries: entries, err: err}
	}
}

func deleteSessionCmd(s domain.SessionSummary) tea.Cmd {
	return func() tea.Msg {
		_, err := trash.Send(s)
		return deleteResultMsg{sessionID: s.ID, err: err}
	}
}

func restoreTrashCmd(sessionID string) tea.Cmd {
	return func() tea.Msg {
		dest, err := trash.Restore(sessionID)
		return restoreResultMsg{sessionID: sessionID, destPath: dest, err: err}
	}
}

func findTrashEntry(es []trash.Entry, id string) *trash.Entry {
	for i := range es {
		if es[i].SessionID == id {
			return &es[i]
		}
	}
	return nil
}
