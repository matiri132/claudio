package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/matiri132/claudio/internal/clients"
)

func trueColor(t *testing.T) {
	t.Helper()
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev) })
}

// rgbSeq is the foreground escape lipgloss writes for a hex colour, so the
// test does not depend on how it rounds.
func rgbSeq(hex string) string {
	s := lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("x")
	return s[:strings.Index(s, "x")]
}

func TestProjectNamesAreColoured(t *testing.T) {
	trueColor(t)
	app := newTestApp(t)
	acme := app.Sessions().colorOf("/home/u/acme-api", "acme-api").Background
	initech := app.Sessions().colorOf("/home/u/initech-web", "initech-web").Background
	if acme == initech {
		t.Fatalf("fixture projects share a palette colour (%s); pick other fixture names", acme)
	}
	view := app.View()
	for name, hex := range map[string]string{"acme-api": acme, "initech-web": initech} {
		if !strings.Contains(view, rgbSeq(hex)+name) {
			t.Errorf("%s is not painted in %s", name, hex)
		}
	}
	// Painting must not move columns: the WORKING DIR column starts at the
	// same screen column on both project rows.
	var cols []int
	for _, l := range strings.Split(view, "\n") {
		plain := ansi.Strip(l)
		if i := strings.Index(plain, "/home/u/"); i >= 0 && strings.Contains(plain, "-") {
			cols = append(cols, ansi.StringWidth(plain[:i]))
		}
	}
	if len(cols) < 2 || cols[0] != cols[1] {
		t.Errorf("WORKING DIR column positions: %v", cols)
	}

	// The session list paints the project column too.
	press(app, "j", "enter")
	if !strings.Contains(app.View(), rgbSeq(acme)+"acme-api") {
		t.Error("session list does not paint the project")
	}
}

func TestColorPicker(t *testing.T) {
	app := newTestApp(t)
	press(app, "j") // acme-api in the project list
	app.commandMode = false
	app.execCommand("color")
	p, ok := app.Overlay().(*colorPicker)
	if !ok {
		t.Fatalf("overlay = %T, want the colour picker", app.Overlay())
	}
	if p.target.project != "acme-api" || p.target.client != "acme-api" {
		t.Errorf("target = %+v", p.target)
	}
	view := app.View()
	for _, want := range []string{":color  ▸  acme-api  (client acme-api)", "current: #", "client's palette colour", "← current", "blue    #7aa2f7", "[c] whole client"} {
		if !strings.Contains(view, want) {
			t.Errorf("picker missing %q", want)
		}
	}

	// Move to a colour and set it for the project.
	idx := (p.cursor + 2) % len(clients.Palette)
	for p.cursor != idx {
		if p.cursor < idx {
			press(app, "j")
		} else {
			press(app, "k")
		}
	}
	want := clients.Palette[idx]
	_, cmd := p.Update(keyMsg("enter"))
	res, _ := cmd().(ResultMsg)
	if !strings.Contains(res.Info, "project acme-api is now "+want) {
		t.Fatalf("enter: %+v", res)
	}
	if got := app.Sessions().meta.ProjectColors()["/home/u/acme-api"]; got != want {
		t.Errorf("stored project colour = %q, want %q", got, want)
	}
	if c := app.Sessions().colorOf("/home/u/acme-api", "acme-api"); c.Background != want || c.Source != "project" {
		t.Errorf("resolved = %+v", c)
	}

	// c sets the whole client; r resets the project to the client colour.
	app.OpenOverlay(&colorPicker{v: app.Sessions(), target: p.target})
	p2 := app.Overlay().(*colorPicker)
	_, cmd = p2.Update(keyMsg("c"))
	if res, _ := cmd().(ResultMsg); !strings.Contains(res.Info, "client acme-api is now") {
		t.Errorf("c: %+v", res)
	}
	_, cmd = p2.Update(keyMsg("r"))
	cmd()
	if _, still := app.Sessions().meta.ProjectColors()["/home/u/acme-api"]; still {
		t.Error("r did not remove the project colour")
	}
	if c := app.Sessions().colorOf("/home/u/acme-api", "acme-api"); c.Source != "client" {
		t.Errorf("after reset the client colour applies: %+v", c)
	}
	if next, _ := p2.Update(keyMsg("esc")); next != nil {
		t.Error("esc must close the picker")
	}
}

func TestColorSubcommands(t *testing.T) {
	app := newTestApp(t)
	if exec1(t, app, "color"); app.Overlay() != nil {
		// cursor starts on the first project: the picker opens
		app.OpenOverlay(nil)
	}
	press(app, "j")
	if res, _ := exec1(t, app, "color client #abc").(ResultMsg); !strings.Contains(res.Info, "client acme-api is now #aabbcc") {
		t.Errorf("client set: %+v", res)
	}
	if res, _ := exec1(t, app, "color client reset").(ResultMsg); !strings.Contains(res.Info, "back to its palette colour") {
		t.Errorf("client reset: %+v", res)
	}
	exec1(t, app, "color client")
	if !strings.Contains(app.View(), ":color client #rrggbb") {
		t.Error("incomplete subcommand must show the usage")
	}
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}
