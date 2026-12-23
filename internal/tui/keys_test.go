package tui

import (
	"maps"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// keepRegistries restores the command and key registries after a test
// that registers its own: RegisterCommand writes to both.
func keepRegistries(t *testing.T) {
	t.Helper()
	cmds := slices.Clone(commandRegistry)
	keys := maps.Clone(keymap)
	for sc, bs := range keys {
		keys[sc] = slices.Clone(bs)
	}
	extra := slices.Clone(extraScopes)
	t.Cleanup(func() { commandRegistry, keymap, extraScopes = cmds, keys, extra })
}

func TestRegisterKeysRejectsDuplicates(t *testing.T) {
	keepRegistries(t)
	mustPanic := func(name string, b Binding) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: expected a panic", name)
			}
		}()
		RegisterKeys(ScopeTrash, b)
	}
	mustPanic("same keys twice", Binding{Keys: "↵/l", Hint: "again"})
	mustPanic("no keys", Binding{Hint: "nothing"})
	mustPanic("no text", Binding{Keys: "q"})
}

func TestHintsSkipTaggedAndDanger(t *testing.T) {
	keepRegistries(t)
	const sc Scope = "test scope"
	RegisterKeys(sc,
		Binding{Keys: "a", Hint: "one"},
		Binding{Keys: "b", Hint: "two", Tag: "x"},
		Binding{Keys: "c", Help: "help only"},
		Binding{Keys: "D", Hint: "delete", Danger: true},
	)
	if got, want := hintLine(sc), "[a] one • [b] two • [D] delete"; got != want {
		t.Errorf("hintLine = %q, want %q", got, want)
	}
	if got, want := hintLine(sc, "x"), "[a] one • [D] delete"; got != want {
		t.Errorf("hintLine skipping x = %q, want %q", got, want)
	}
	if !slices.Contains(helpScopes(), sc) {
		t.Error("a scope a feature registers is missing from the help")
	}
}

func TestFitHintsKeepsTheLastItem(t *testing.T) {
	line := "[a] one • [b] two • [c] three • [?] help"
	if got := fitHints(line, 200); got != line {
		t.Errorf("a line that fits changed: %q", got)
	}
	if got, want := fitHints(line, 20), "[a] one • [?] help"; got != want {
		t.Errorf("fitHints(20) = %q, want %q", got, want)
	}
	if got := fitHints("no separators here", 5); got != "no separators here" {
		t.Errorf("a line without items changed: %q", got)
	}
}

// Every footer and the header must fit the terminal at the widths the
// window takes on a tiling window manager.
func TestHeaderAndFooterFitTheWidth(t *testing.T) {
	for _, w := range []int{200, 160, 120, 100, 80, 60} {
		app := newTestApp(t)
		send(app, tea.WindowSizeMsg{Width: w, Height: 40})
		lines := strings.Split(app.View(), "\n")
		header, footer := lines[0], lines[len(lines)-1]
		if !strings.HasPrefix(header, "claudio") {
			t.Errorf("width %d: header %q does not start with the name", w, header)
		}
		if lipgloss.Width(header) > w || lipgloss.Width(footer) > w {
			t.Errorf("width %d: header %d or footer %d cells wide", w, lipgloss.Width(header), lipgloss.Width(footer))
		}
		if !strings.HasSuffix(footer, "[?] help") {
			t.Errorf("width %d: footer lost the help key: %q", w, footer)
		}
	}
}

func TestHeaderShowsTheLimits(t *testing.T) {
	l := limit{known: true, pct: 58, resetsAt: 0}
	if got := l.render("5h", true, true); got != "5h ━━━━━━──── 58%" {
		t.Errorf("gauge with bar = %q", got)
	}
	if got := l.render("5h", false, true); got != "5h 58%" {
		t.Errorf("gauge without bar = %q", got)
	}
	if got := (limit{}).render("7d", true, true); got != "7d —" {
		t.Errorf("unknown limit = %q", got)
	}
	if got := (limit{known: true, pct: 140}).render("7d", true, false); !strings.HasPrefix(got, "7d ━━━━━━━━━━ ") {
		t.Errorf("a percentage over 100 must fill the bar, not overflow it: %q", got)
	}
}

func TestHelpCardScrolls(t *testing.T) {
	app := newTestApp(t)
	send(app, tea.WindowSizeMsg{Width: 100, Height: 30})
	press(app, "?")
	first := app.View()
	if !strings.Contains(first, "lines 1–") {
		t.Fatalf("a help taller than the screen must say which lines it shows:\n%s", first)
	}
	press(app, "G")
	if app.sessions.helpOffset == 0 {
		t.Fatal("G did not scroll the help")
	}
	all := helpBodyLines(app.sessions.cardWidth() - 4)
	if last := strings.TrimSpace(all[len(all)-1]); !strings.Contains(app.View(), last) {
		t.Errorf("G does not show the last line of the help, %q", last)
	}
	press(app, "g")
	if app.sessions.helpOffset != 0 {
		t.Errorf("g left the help at line %d", app.sessions.helpOffset+1)
	}
	press(app, "esc")
	if app.sessions.mode == modeHelp {
		t.Error("esc did not close the help")
	}
}
