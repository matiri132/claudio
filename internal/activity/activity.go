// Package activity holds what the home screen's tree needs to know about
// boards and running sessions, without depending on the features that
// fill them.
package activity

import (
	"time"

	"github.com/matiri132/claudio/internal/domain"
)

// MaxStars is how many starred sessions get a number key (1..9).
const MaxStars = 9

// Board is a saved board as the tree lists it. The boards feature fills
// it; the tree only needs to know where it belongs and how recent it is.
type Board struct {
	// ID identifies the board for the feature that lists it.
	ID       string
	Name     string
	Projects []string // folders of the projects its sessions belong to
	Sessions int
	// SessionIDs are its sessions at the last save; M sends a message to
	// those still open.
	SessionIDs []string
	// Saved: the user kept the board, so it stays listed whatever its age.
	Saved   bool
	SavedAt time.Time
	State   string    // "open", "suspended", "closed", or "" when the feature has none
	Since   time.Time // when it entered State; shown instead of SavedAt when not open
	// Workspaces hold its windows, as the window manager names them
	// ("3: api").
	Workspaces []string
	Note       string // where it is, in a few words ("ws 3 · 2 sessions"); "" for the count
}

// Open reports whether a session has a running claude.
func Open(s domain.SessionSummary) bool {
	return s.Live || s.Status != ""
}
