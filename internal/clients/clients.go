// Package clients tells which client a session belongs to and which colour
// identifies that client. claudio uses the colour for the header of session
// windows and for the badge in Claude Code's status line, so the same
// client looks the same everywhere.
package clients

import (
	"hash/fnv"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Client is a session's client and the colours of its project.
type Client struct {
	Name       string
	Background string // #rrggbb
	Foreground string // #rrggbb, readable on Background
	// Source says where Background came from: "project", "client",
	// "config" or "palette".
	Source string
}

// Chosen are the colours set from claudio with :color.
type Chosen struct {
	Clients  map[string]string // client name → colour
	Projects map[string]string // project folder → colour
}

// Palette gives clients without a chosen colour one picked by name, so a
// client keeps its colour across runs and machines. The colours are mid
// tones that stay distinct from each other on dark and light desktops.
var Palette = []string{
	"#7aa2f7", "#ff9e64", "#9ece6a", "#bb9af7", "#7dcfff", "#e0af68",
	"#f7768e", "#73daca", "#c0a36e", "#b4f9f8", "#ff79c6", "#a9b1d6",
}

// PaletteNames name the palette colours, in the same order, for pickers.
var PaletteNames = []string{
	"blue", "orange", "green", "purple", "cyan", "amber",
	"red", "teal", "sand", "ice", "pink", "grey",
}

const (
	darkText  = "#1a1b26"
	lightText = "#ffffff"
)

// Name returns the client of a session folder: the first folder below a
// configured root ("~/clientes/*" → "acme" for ~/clientes/acme/api/x),
// otherwise fallback (the project name).
func Name(cfg config.ClientsConfig, dir, fallback string) string {
	dir = filepath.Clean(dir)
	for _, root := range cfg.Roots {
		base, ok := strings.CutSuffix(strings.TrimSpace(root), "/*")
		if !ok {
			continue
		}
		base = filepath.Clean(expandHome(base))
		rel, err := filepath.Rel(base, dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		return strings.Split(rel, string(filepath.Separator))[0]
	}
	return fallback
}

func expandHome(p string) string {
	if p == "~" {
		return pathutil.Home()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(pathutil.Home(), p[2:])
	}
	return p
}

// Resolve returns the client of a folder and the colour it is shown in:
// the colour of the project that contains the folder, when one was set;
// otherwise the client's, set from claudio, then from the config file;
// otherwise the client's palette colour. Projects of one client therefore
// share its colour until one of them is given its own.
func Resolve(cfg config.ClientsConfig, chosen Chosen, dir, fallback string) Client {
	name := Name(cfg, dir, fallback)
	bg, source := "", ""
	if c, ok := NormalizeColor(projectColor(chosen.Projects, dir)); ok {
		bg, source = c, "project"
	} else if c, ok := NormalizeColor(chosen.Clients[name]); ok {
		bg, source = c, "client"
	} else if c, ok := NormalizeColor(cfg.Colors[name]); ok {
		bg, source = c, "config"
	} else {
		bg, source = PaletteColor(name), "palette"
	}
	return Client{Name: name, Background: bg, Foreground: TextOn(bg), Source: source}
}

// projectColor finds the colour of the deepest project folder that is dir
// or contains it: sessions in a sub-folder belong to the project above.
func projectColor(projects map[string]string, dir string) string {
	dir = filepath.Clean(dir)
	best, color := -1, ""
	for path, c := range projects {
		path = filepath.Clean(path)
		if dir != path && !strings.HasPrefix(dir, path+string(filepath.Separator)) {
			continue
		}
		if len(path) > best {
			best, color = len(path), c
		}
	}
	return color
}

// PaletteColor is the palette colour a name maps to.
func PaletteColor(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(name)))
	return Palette[int(h.Sum32()%uint32(len(Palette)))]
}

// NormalizeColor accepts "#rgb", "#rrggbb" and the same without "#", and
// returns lower-case "#rrggbb".
func NormalizeColor(s string) (string, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return "", false
	}
	if _, err := strconv.ParseUint(s, 16, 32); err != nil {
		return "", false
	}
	return "#" + strings.ToLower(s), true
}

// RGB splits "#rrggbb" into its components.
func RGB(hex string) (r, g, b int) {
	c, ok := NormalizeColor(hex)
	if !ok {
		return 0, 0, 0
	}
	v, _ := strconv.ParseUint(c[1:], 16, 32)
	return int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)
}

// TextOn picks dark or light text for a background, by WCAG relative
// luminance: dark text on anything brighter than mid grey.
func TextOn(bg string) string {
	r, g, b := RGB(bg)
	lin := func(c int) float64 {
		v := float64(c) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	l := 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
	if l > 0.179 {
		return darkText
	}
	return lightText
}
