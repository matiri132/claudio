package table

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A coloured cell must be cut and padded by what is visible, so every row
// keeps the same width and the columns stay aligned. Upstream counted the
// escape codes as text and cut them in half.
func TestColouredCellsKeepTheColumnsAligned(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	paint := func(s string) string { return lipgloss.NewStyle().Foreground(lipgloss.Color("#7aa2f7")).Render(s) }
	m := New(
		WithColumns([]Column{{Title: "PROJECT", Width: 10}, {Title: "DIR", Width: 6}}),
		WithRows([]Row{
			{paint("acme-api-with-a-long-name"), "/w"},
			{paint("ab"), "/x"},
			{"plain", "/y"},
		}),
		WithHeight(5),
	)
	m.SetCursor(2)
	lines := strings.Split(m.View(), "\n")
	var rows []string
	for _, l := range lines[1:] {
		if strings.TrimSpace(ansi.Strip(l)) != "" {
			rows = append(rows, l)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %q", rows)
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w != 10+6+4 {
			t.Errorf("row %d is %d cells wide, want 20: %q", i, w, r)
		}
	}
	if !strings.Contains(rows[0], "\x1b[38;2;") || !strings.Contains(ansi.Strip(rows[0]), "acme-api-…") {
		t.Errorf("long coloured cell not truncated with its colour kept: %q", rows[0])
	}
	// The second column starts at the same screen column on every row
	// (counted in cells: "…" is one cell but three bytes).
	at := func(row, s string) int {
		plain := ansi.Strip(row)
		return ansi.StringWidth(plain[:strings.Index(plain, s)])
	}
	col := at(rows[0], "/w")
	for i, want := range []string{"/w", "/x", "/y"} {
		if got := at(rows[i], want); got != col {
			t.Errorf("row %d: second column at %d, want %d: %q", i, got, col, ansi.Strip(rows[i]))
		}
	}
}

// The selected row is drawn in the selection colours only: a cell's own
// colour and its reset must not break the selection halfway.
func TestSelectedRowDropsCellColours(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })

	paint := lipgloss.NewStyle().Foreground(lipgloss.Color("#7aa2f7")).Render
	m := New(
		WithColumns([]Column{{Title: "A", Width: 8}, {Title: "B", Width: 8}}),
		WithRows([]Row{{paint("acme"), "x"}, {"other", "y"}}),
		WithHeight(5),
	)
	s := DefaultStyles()
	s.Selected = s.Selected.Background(lipgloss.Color("#5f00ff"))
	m.SetStyles(s)
	m.SetCursor(0)
	sel := strings.Split(m.View(), "\n")[1]
	if strings.Contains(sel, "38;2;12") {
		t.Errorf("selected row kept the cell colour: %q", sel)
	}
	// Both cells carry the selection background.
	if strings.Count(sel, "48;2;95;0;255") < 2 {
		t.Errorf("selection background not on every cell: %q", sel)
	}
}
