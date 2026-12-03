package clients

import (
	"path/filepath"
	"testing"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/testkit"
)

func TestName(t *testing.T) {
	home := testkit.Home(t)
	cfg := config.ClientsConfig{Roots: []string{"~/clientes/*", "/work/clients/*", "/ignored/without-star"}}
	cases := []struct{ dir, want string }{
		{filepath.Join(home, "clientes/acme"), "acme"},
		{filepath.Join(home, "clientes/acme/api/infra"), "acme"},
		{filepath.Join(home, "clientes/initech-web/"), "initech-web"},
		{"/work/clients/globex/repo", "globex"},
		{filepath.Join(home, "clientes"), "fallback"},         // the root itself is not a client
		{filepath.Join(home, "clientes-old/acme"), "fallback"}, // a sibling with a common prefix
		{"/ignored/without-star/x", "fallback"},
		{filepath.Join(home, "development/claudio"), "fallback"},
	}
	for _, c := range cases {
		if got := Name(cfg, c.dir, "fallback"); got != c.want {
			t.Errorf("Name(%q) = %q, want %q", c.dir, got, c.want)
		}
	}
	if got := Name(config.ClientsConfig{}, "/x/y", "proj"); got != "proj" {
		t.Errorf("no roots: %q", got)
	}
}

func TestResolveColourPrecedence(t *testing.T) {
	home := testkit.Home(t)
	dir := filepath.Join(home, "clientes/acme/api")
	cfg := config.ClientsConfig{Roots: []string{"~/clientes/*"}, Colors: map[string]string{"acme": "#8B0000"}}

	if c := Resolve(cfg, nil, dir, ""); c.Name != "acme" || c.Background != "#8b0000" || c.Foreground != "#ffffff" {
		t.Errorf("config colour: %+v", c)
	}
	if c := Resolve(cfg, map[string]string{"acme": "eee"}, dir, ""); c.Background != "#eeeeee" || c.Foreground != "#1a1b26" {
		t.Errorf("chosen colour wins and gets dark text: %+v", c)
	}
	if c := Resolve(cfg, map[string]string{"acme": "not-a-colour"}, dir, ""); c.Background != "#8b0000" {
		t.Errorf("an invalid chosen colour must be ignored: %+v", c)
	}
	cfg.Colors = nil
	a, b := Resolve(cfg, nil, dir, ""), Resolve(cfg, nil, filepath.Join(home, "clientes/acme/web"), "")
	if a.Background != b.Background || a.Background != PaletteColor("acme") {
		t.Errorf("two folders of one client must share the palette colour: %+v %+v", a, b)
	}
}

func TestPaletteIsStableAndSpread(t *testing.T) {
	if PaletteColor("acme") != PaletteColor("ACME") {
		t.Error("palette must not depend on letter case")
	}
	seen := map[string]bool{}
	for _, n := range []string{"acme", "initech", "globex", "umbrella", "hooli", "vandelay", "stark", "wayne"} {
		seen[PaletteColor(n)] = true
	}
	if len(seen) < 5 {
		t.Errorf("8 names map to only %d colours", len(seen))
	}
	for _, c := range Palette {
		if _, ok := NormalizeColor(c); !ok {
			t.Errorf("palette colour %q is not valid", c)
		}
	}
}

func TestNormalizeColorAndText(t *testing.T) {
	for in, want := range map[string]string{"#ABC": "#aabbcc", "7aa2f7": "#7aa2f7", " #7AA2F7 ": "#7aa2f7"} {
		if got, ok := NormalizeColor(in); !ok || got != want {
			t.Errorf("NormalizeColor(%q) = %q, %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "#12", "#12345", "#gggggg", "red", "#1234567"} {
		if _, ok := NormalizeColor(bad); ok {
			t.Errorf("NormalizeColor(%q) accepted", bad)
		}
	}
	if TextOn("#000000") != "#ffffff" || TextOn("#ffffff") != "#1a1b26" || TextOn("#7aa2f7") != "#1a1b26" || TextOn("#1f3a93") != "#ffffff" {
		t.Error("TextOn picks the wrong contrast")
	}
	if r, g, b := RGB("#7aa2f7"); r != 0x7a || g != 0xa2 || b != 0xf7 {
		t.Errorf("RGB = %d %d %d", r, g, b)
	}
}
