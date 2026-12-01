package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/commands"
	"github.com/matiri132/claudio/internal/config"
)

func exec1(t *testing.T, app *App, line string) tea.Msg {
	t.Helper()
	app.commandMode = false
	cmd := app.execCommand(line)
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestCmdAddAndRun(t *testing.T) {
	saved := runSavedCommand
	t.Cleanup(func() { runSavedCommand = saved })
	var ranName, ranDir, ranRun string
	runSavedCommand = func(_ config.Config, c commands.Command, dir string) error {
		ranName, ranRun, ranDir = c.Name, c.Run, dir
		return nil
	}

	app := newTestApp(t)
	press(app, "j") // project acme-api under the cursor

	if exec1(t, app, "cmd add broken"); !strings.Contains(app.View(), ":cmd add [-g] <name> :: <command>") {
		t.Error("malformed add must show the usage")
	}
	if r, _ := exec1(t, app, "cmd add tests :: make test | tee out.log").(ResultMsg); r.Err != "" || !strings.Contains(r.Info, "saved command tests") {
		t.Fatalf("project add: %+v", r)
	}
	if r, _ := exec1(t, app, "cmd add -g sso :: aws sso login --profile $AWS_PROFILE").(ResultMsg); r.Err != "" {
		t.Fatalf("global add: %+v", r)
	}
	if r, _ := exec1(t, app, "cmd add tests :: other").(ResultMsg); !strings.Contains(r.Err, "already exists") {
		t.Errorf("duplicate add: %+v", r)
	}
	all, err := commands.Load()
	if err != nil || len(all) != 2 || all[0].Project != "/home/u/acme-api" || !all[1].Global() {
		t.Fatalf("stored: %+v err=%v", all, err)
	}

	send(app, exec1(t, app, "cmd"))
	if app.Overlay() == nil {
		t.Fatal(":cmd did not open")
	}
	snapshot(t, app, "commands")
	view := app.View()
	if !strings.Contains(view, "2 commands") || !strings.Contains(view, "make test | tee out.log") {
		t.Errorf("list:\n%s", view)
	}

	// Enter runs the project command (listed first) in the project dir.
	o := app.Overlay().(*commandsOverlay)
	_, cmd := o.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if r, _ := cmd().(ResultMsg); !strings.Contains(r.Info, "running tests") {
		t.Errorf("run result: %+v", r)
	}
	if ranName != "tests" || ranRun != "make test | tee out.log" || ranDir != "/home/u/acme-api" {
		t.Errorf("ran %q %q in %q", ranName, ranRun, ranDir)
	}
	press(app, "esc")

	// Another project only sees the global command.
	press(app, "k")
	send(app, exec1(t, app, "cmd"))
	view = app.View()
	if !strings.Contains(view, "1 commands") || strings.Contains(view, "make test") {
		t.Errorf("project scoping leaked:\n%s", view)
	}
}

func TestCmdEmptyAndBrokenFile(t *testing.T) {
	app := newTestApp(t)
	send(app, exec1(t, app, "cmd"))
	if !strings.Contains(app.View(), "no saved commands for this directory") {
		t.Errorf("empty state:\n%s", app.View())
	}
	press(app, "esc")
	if exec1(t, app, "cmd nonsense"); !strings.Contains(app.View(), ":cmd  or  :cmd add") {
		t.Error("unknown sub-command must show the usage")
	}
}

func TestParseCmdAdd(t *testing.T) {
	cases := []struct {
		in, name, run string
		global, ok    bool
	}{
		{"add a :: b", "a", "b", false, true},
		{"add -g a b :: c :: d", "a b", "c :: d", true, true}, // only the first :: separates
		{"add   spaced name  ::  echo 'x'  ", "spaced name", "echo 'x'", false, true},
		{"add a ::", "", "", false, false},
		{"add :: b", "", "", false, false},
		{"add a b", "", "", false, false},
	}
	for _, c := range cases {
		name, run, global, err := parseCmdAdd(c.in)
		if (err == nil) != c.ok || name != c.name || run != c.run || global != c.global {
			t.Errorf("parseCmdAdd(%q) = %q, %q, %v, %v", c.in, name, run, global, err)
		}
	}
}
