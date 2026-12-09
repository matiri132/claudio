package sessionlabel

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/testkit"
	"github.com/matiri132/claudio/internal/wm"
)

func TestBuildAndViews(t *testing.T) {
	home := testkit.Home(t)
	cfg := config.ClientsConfig{Roots: []string{"~/clientes/*"}, Colors: map[string]string{"acme": "#7aa2f7"}}
	l := Build(cfg, clients.Chosen{}, filepath.Join(home, "clientes/acme/api"), "api", "  ACME-118 ACME-121   nightly ETL retries ")
	d := l.Decoration()
	if d.Label != "ACME" || d.Text != "ACME-118 ACME-121  nightly ETL retries" || d.Background != "#7aa2f7" || d.Foreground != "#1a1b26" {
		t.Errorf("decoration = %+v", d)
	}
	if l.Badge() != "ACME · ACME-118" {
		t.Errorf("badge = %q", l.Badge())
	}

	// Outside every client root the project name is the client; a
	// generated "(untitled)" is not shown.
	l = Build(cfg, clients.Chosen{}, "/w/claudio", "claudio", "(untitled)")
	if d := l.Decoration(); d.Label != "CLAUDIO" || d.Text != "" || l.Badge() != "CLAUDIO" {
		t.Errorf("no title: %+v %q", d, l.Badge())
	}
	if Build(cfg, clients.Chosen{}, "/w/x", "x", "a").Key() == Build(cfg, clients.Chosen{Clients: map[string]string{"x": "#000000"}}, "/w/x", "x", "a").Key() {
		t.Error("a colour change must change the key")
	}
}

func TestWriteStatus(t *testing.T) {
	testkit.Home(t)
	l := Build(config.ClientsConfig{}, clients.Chosen{}, "/w/acme", "acme", "ACME-1 x\x1b[31m")
	if err := WriteStatus("abc", l); err != nil {
		t.Fatal(err)
	}
	var got statusFile
	data, _ := os.ReadFile(filepath.Join(Dir(), "abc.json"))
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Badge != "ACME · ACME-1" || got.BG != l.Client.Background || got.FG != l.Client.Foreground {
		t.Errorf("status = %+v", got)
	}
	for _, bad := range []string{"", "../x", "a/b", ".hidden"} {
		if err := WriteStatus(bad, l); err == nil {
			t.Errorf("id %q accepted", bad)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(Dir(), ".label-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestDecorateRetriesUntilTheWindowExists(t *testing.T) {
	saved := decorateWait
	t.Cleanup(func() { decorateWait = saved })
	decorateWait = time.Millisecond
	n := 0
	env := wm.Env{
		Getenv:   func(k string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "i3"}[k] },
		LookPath: func(string) (string, error) { return "/usr/bin/i3-msg", nil },
		Run: func(string, ...string) (string, error) {
			n++
			if n <= 4 { // role and title attempts of the first two rounds
				return `[{"success":false}]`, nil
			}
			return `[{"success":true},{"success":true}]`, nil
		},
	}
	if err := Decorate(wm.Detect(env), "abc", Build(config.ClientsConfig{}, clients.Chosen{}, "/w/a", "a", "")); err != nil {
		t.Fatalf("err = %v after %d calls", err, n)
	}
	// A manager without headers is not an error.
	noHeaders := wm.Env{Getenv: func(string) string { return "" }, LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}
	if err := Decorate(wm.Detect(noHeaders), "abc", Label{}); err != nil {
		t.Errorf("no decorator: %v", err)
	}
}
