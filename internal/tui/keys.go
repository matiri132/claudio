package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/matiri132/claudio/internal/tui/theme"
)

// Key registry: the one description of every key, per place where it
// works. Footers and the help card are drawn from it, so a key documented
// in one is documented in the other. Handling a key stays in each view's
// Update; the registry only describes it.

// Scope is where a binding works. Its value is the section title of the
// help card.
type Scope string

const (
	ScopeEverywhere Scope = "everywhere"
	ScopeTree       Scope = "session tree"
	ScopeTreeBoard  Scope = "session tree, on a board"
	ScopeFilter     Scope = "filter"
	ScopeProjects   Scope = "project table"
	ScopeSessions   Scope = "session table"
	ScopeLists      Scope = "commands with a key"
	ScopeDescribe   Scope = "describe card"
	ScopeBoards     Scope = "board list"
	ScopeView       Scope = "conversation"
	ScopeSearch     Scope = "conversation search"
	ScopeArtifacts  Scope = "artifacts"
	ScopeCommands   Scope = "saved commands"
	ScopeColors     Scope = "colour picker"
	ScopeMessage    Scope = "message"
	ScopeTrash      Scope = "trash"
	ScopeRoadmap    Scope = "roadmap"
	ScopeMove       Scope = "move browser"
	ScopeConfirm    Scope = "confirmations"
	ScopeHelp       Scope = "help"
)

// scopeOrder is the order of the help card's sections. Scopes a feature
// registers and that are not listed here follow, in registration order.
var scopeOrder = []Scope{
	ScopeEverywhere, ScopeTree, ScopeTreeBoard, ScopeFilter, ScopeProjects, ScopeSessions, ScopeLists,
	ScopeDescribe, ScopeBoards, ScopeView, ScopeSearch,
	ScopeArtifacts, ScopeCommands, ScopeColors, ScopeMessage, ScopeTrash,
	ScopeRoadmap, ScopeMove, ScopeConfirm, ScopeHelp,
}

// Binding describes one key, or one group of keys with one meaning.
type Binding struct {
	// Keys is the key as shown: "↵/l", "1..9", "ctrl+s".
	Keys string
	// Hint is the footer text. Empty keeps the binding out of the footer.
	Hint string
	// Help is the help card text; empty uses Hint.
	Help string
	// Danger marks a key that closes windows, ends sessions or deletes
	// something: it is drawn in the danger colour.
	Danger bool
	// Tag lets a footer leave the binding out when it does not apply at
	// the moment (see hints).
	Tag string
}

func (b Binding) helpText() string {
	if b.Help != "" {
		return b.Help
	}
	return b.Hint
}

var (
	keymap      = map[Scope][]Binding{}
	extraScopes []Scope
)

// RegisterKeys describes keys of a scope. It panics when a scope lists the
// same keys twice: registration happens in init(), so the first test run
// fails.
func RegisterKeys(scope Scope, bs ...Binding) {
	if _, known := keymap[scope]; !known && !slices.Contains(scopeOrder, scope) {
		extraScopes = append(extraScopes, scope)
	}
	for _, b := range bs {
		if b.Keys == "" || b.helpText() == "" {
			panic(fmt.Sprintf("tui: a key of %q needs Keys and a Hint or Help", scope))
		}
		for _, have := range keymap[scope] {
			if have.Keys == b.Keys {
				panic(fmt.Sprintf("tui: key %q described twice in %q", b.Keys, scope))
			}
		}
		keymap[scope] = append(keymap[scope], b)
	}
}

// Bindings returns the keys of a scope, in registration order.
func Bindings(scope Scope) []Binding { return keymap[scope] }

var (
	hintStyle   = lipgloss.NewStyle().Faint(true)
	hintDanger  = lipgloss.NewStyle().Foreground(theme.Danger)
	hintSepText = " • "
	hintSep     = hintStyle.Render(hintSepText)
)

// hints is the footer for the given scopes, in that order: every binding
// with a Hint, except the ones whose Tag is in skip.
func hints(scopes []Scope, skip ...string) string {
	var parts []string
	for _, sc := range scopes {
		for _, b := range keymap[sc] {
			if b.Hint == "" || (b.Tag != "" && slices.Contains(skip, b.Tag)) {
				continue
			}
			text := "[" + b.Keys + "] " + b.Hint
			if b.Danger {
				parts = append(parts, hintDanger.Render(text))
			} else {
				parts = append(parts, hintStyle.Render(text))
			}
		}
	}
	return strings.Join(parts, hintSep)
}

// hintLine is the footer of one scope.
func hintLine(scope Scope, skip ...string) string { return hints([]Scope{scope}, skip...) }

// fitHints drops footer items that do not fit the width, from the one
// before last backwards: the last item (help, or back) always stays. A
// footer with no separators, or that fits, is returned as it is.
func fitHints(line string, width int) string {
	if width <= 0 || lipgloss.Width(line) <= width {
		return line
	}
	sep := hintSep
	parts := strings.Split(line, sep)
	if len(parts) == 1 {
		sep = hintSepText
		parts = strings.Split(line, sep)
	}
	for len(parts) > 2 && lipgloss.Width(strings.Join(parts, sep)) > width {
		parts = append(parts[:len(parts)-2], parts[len(parts)-1])
	}
	return strings.Join(parts, sep)
}

// helpScopes is every scope with keys, in help card order.
func helpScopes() []Scope {
	var out []Scope
	for _, sc := range append(slices.Clone(scopeOrder), extraScopes...) {
		if len(keymap[sc]) > 0 {
			out = append(out, sc)
		}
	}
	return out
}

func init() {
	RegisterKeys(ScopeEverywhere,
		Binding{Keys: ":", Hint: "cmd", Help: "command mode; Tab completes"},
		Binding{Keys: "r", Help: "refresh"},
		Binding{Keys: "ctrl+c", Help: "quit"},
		Binding{Keys: "?", Hint: "help", Help: "this help"},
	)
	RegisterKeys(ScopeTree,
		Binding{Keys: "↵", Hint: "open", Help: "focus an open session's window, resume a closed one, or fold and unfold a row"},
		Binding{Keys: "/", Hint: "filter", Help: "list only the sessions whose client, project, ticket or title match"},
		Binding{Keys: "tab", Hint: "projects", Help: "every project in a table, with all its sessions (claudio opens on the last view used)"},
		Binding{Keys: "esc", Hint: "clear filter", Help: "drop the filter", Tag: "filter"},
		Binding{Keys: "s", Hint: "star", Help: "star or unstar the session", Tag: "session"},
		Binding{Keys: "M", Hint: "message", Help: "message the open sessions of the session's board, or the session", Tag: "session"},
		Binding{Keys: "→←/lh", Hint: "fold", Help: "unfold a row, or fold it; on a row without children, ← goes up to the row above it"},
		Binding{Keys: "d", Hint: "describe", Help: "describe the session or the project"},
		Binding{Keys: "D", Hint: "delete", Help: "send the session to the trash, after asking", Danger: true, Tag: "session"},
		Binding{Keys: "1..9", Hint: "resume ★", Help: "resume the starred session with that number", Tag: "pinned"},
		Binding{Keys: "⇧1..9", Hint: "unstar", Help: "unstar the starred session with that number (US layout)", Tag: "pinned"},
		Binding{Keys: "↑↓/jk", Help: "move"},
		Binding{Keys: "g/G", Help: "first / last row"},
		Binding{Keys: "ctrl+d/u", Help: "move a quarter of the screen down / up (also PgDn/PgUp)"},
	)
	RegisterKeys(ScopeTreeBoard,
		Binding{Keys: "↵", Hint: "resume / focus", Help: "resume the board on a new workspace, or focus it when every session is open"},
		Binding{Keys: "M", Hint: "message", Help: "message every open session of the board"},
		Binding{Keys: "w", Hint: "save / unsave", Help: "save the board so it stays listed, or make it auto again"},
		Binding{Keys: "S", Hint: "suspend", Help: "close the board's windows and end its sessions, to resume them later, after asking", Danger: true},
		Binding{Keys: "D", Hint: "close & delete", Help: "close the board's windows, end its sessions and delete it, after asking", Danger: true},
		Binding{Keys: "←/h", Hint: "project", Help: "go up to the project"},
	)
	RegisterKeys(ScopeProjects,
		Binding{Keys: "↵/l", Hint: "open", Help: "every session of the project, old ones included"},
		Binding{Keys: "tab", Hint: "tree", Help: "back to the session tree"},
		Binding{Keys: "d", Hint: "describe", Help: "describe the project"},
		Binding{Keys: "1..9", Hint: "resume ★", Help: "resume the starred session with that number", Tag: "pinned"},
		Binding{Keys: "⇧1..9", Hint: "unstar", Help: "unstar the starred session with that number (US layout)", Tag: "pinned"},
		Binding{Keys: "↑↓/jk", Help: "move"},
		Binding{Keys: "g/G", Help: "first / last project"},
	)
	RegisterKeys(ScopeSessions,
		Binding{Keys: "↵/l", Hint: "resume", Help: "focus an open session's window, resume a closed one"},
		Binding{Keys: "esc/h", Hint: "back", Help: "back to the project table"},
		Binding{Keys: "d", Hint: "describe", Help: "describe the session"},
		Binding{Keys: "s", Hint: "star", Help: "star or unstar the session"},
		Binding{Keys: "D", Hint: "delete", Help: "send the session to the trash, after asking", Danger: true},
		Binding{Keys: "tab", Hint: "tree", Help: "back to the session tree"},
		Binding{Keys: "1..9", Hint: "resume ★", Help: "resume the starred session with that number", Tag: "pinned"},
		Binding{Keys: "↑↓/jk", Help: "move"},
		Binding{Keys: "g/G", Help: "first / last session"},
	)
	RegisterKeys(ScopeFilter,
		Binding{Keys: "↵", Hint: "keep", Help: "keep the filter and go back to the tree"},
		Binding{Keys: "esc", Hint: "clear", Help: "drop the filter"},
		Binding{Keys: "↑↓", Hint: "move", Help: "move while typing"},
	)
	RegisterKeys(ScopeDescribe,
		Binding{Keys: "↵/l", Hint: "resume", Help: "resume the session (session card)", Tag: "session"},
		Binding{Keys: "s", Hint: "star", Help: "star or unstar the session (session card)", Tag: "session"},
		Binding{Keys: "esc/h", Hint: "back", Help: "close the card"},
	)
	RegisterKeys(ScopeTrash,
		Binding{Keys: "↵/l", Hint: "restore", Help: "restore the session, after asking"},
		Binding{Keys: "esc/h", Hint: "back", Help: "back to the list it was opened from"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move"},
	)
	RegisterKeys(ScopeRoadmap,
		Binding{Keys: "+", Hint: "upvote", Help: "vote the item up"},
		Binding{Keys: "-", Hint: "downvote", Help: "vote the item down"},
		Binding{Keys: "f", Hint: "flag", Help: "flag the item"},
		Binding{Keys: "esc/h", Hint: "back", Help: "back to the list it was opened from"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move"},
	)
	RegisterKeys(ScopeMove,
		Binding{Keys: "↵/l", Hint: "enter", Help: "enter the folder, or pick it"},
		Binding{Keys: "h", Hint: "up", Help: "parent folder"},
		Binding{Keys: "c", Hint: "create folder", Help: "create a folder here"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move"},
		Binding{Keys: "esc", Hint: "cancel", Help: "cancel the move"},
	)
	RegisterKeys(ScopeConfirm,
		Binding{Keys: "y", Hint: "confirm", Help: "do it"},
		Binding{Keys: "n/esc/h", Hint: "cancel", Help: "cancel"},
	)
	RegisterKeys(ScopeHelp,
		Binding{Keys: "↑↓/jk", Hint: "scroll", Help: "scroll"},
		Binding{Keys: "g/G", Hint: "top/end", Help: "top / end"},
		Binding{Keys: "?/esc/h", Hint: "close", Help: "close the help"},
	)
}
