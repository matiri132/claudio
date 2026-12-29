package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/matiri132/claudio/internal/pathutil"
)

type Config struct {
	Terminal TerminalConfig `toml:"terminal"`
	Claude   ClaudeConfig   `toml:"claude"`
	New      NewConfig      `toml:"new"`
	Notify   NotifyConfig   `toml:"notify"`
	Clients  ClientsConfig  `toml:"clients"`
	Titles   TitlesConfig   `toml:"titles"`
	Boards   BoardsConfig   `toml:"boards"`
	Activity ActivityConfig `toml:"activity"`
}

// ActivityConfig controls what the session tree lists in now mode; the
// rest goes to its History. Times are spans like "90m", "12h", "3d", "1w" or "1d12h", counted
// from a session's last message.
type ActivityConfig struct {
	// ClosedIdle: a closed session stays in its project this long after its
	// last message. "0" lists no closed session. Empty means
	// DefaultClosedIdle.
	ClosedIdle string `toml:"closed_idle,omitempty"`
	// OpenIdle: an open session with no message for this long goes to the
	// History. Empty or "0" keeps every open session.
	OpenIdle string `toml:"open_idle,omitempty"`
	// ShowClosed lists the closed sessions within ClosedIdle; ShowStarred
	// lists the starred sessions that are neither open nor recent. Unset
	// means true.
	ShowClosed  *bool `toml:"show_closed,omitempty"`
	ShowStarred *bool `toml:"show_starred,omitempty"`
}

// DefaultClosedIdle is how long a closed session stays in its project
// when the config says nothing.
const DefaultClosedIdle = 3 * 24 * time.Hour

// ClosedFor is how long a closed session stays in its project; 0 when closed
// sessions are not listed. A value that does not parse means the default.
func (a ActivityConfig) ClosedFor() time.Duration {
	if a.ShowClosed != nil && !*a.ShowClosed {
		return 0
	}
	if strings.TrimSpace(a.ClosedIdle) == "" {
		return DefaultClosedIdle
	}
	d, err := ParseSpan(a.ClosedIdle)
	if err != nil {
		return DefaultClosedIdle
	}
	return d
}

// OpenIdleAfter is how long an open session may go without a message
// before it goes to the History; 0 keeps them all, as does a value that does
// not parse.
func (a ActivityConfig) OpenIdleAfter() time.Duration {
	d, err := ParseSpan(a.OpenIdle)
	if err != nil {
		return 0
	}
	return d
}

// StarredShown reports whether starred sessions are listed whatever their
// age.
func (a ActivityConfig) StarredShown() bool {
	return a.ShowStarred == nil || *a.ShowStarred
}

var spanPart = regexp.MustCompile(`^(\d+(?:\.\d+)?)(ms|s|m|h|d|w)`)

// ParseSpan reads a span: a Go duration ("90m", "1h30m") that may also use
// days and weeks ("3d", "1w", "1d12h"). "" and "0" are 0; a bare number is
// that many days.
func ParseSpan(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "0", "off", "never":
		return 0, nil
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n >= 0 {
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	unit := map[string]time.Duration{
		"ms": time.Millisecond, "s": time.Second, "m": time.Minute,
		"h": time.Hour, "d": 24 * time.Hour, "w": 7 * 24 * time.Hour,
	}
	var total time.Duration
	for rest := s; rest != ""; {
		m := spanPart.FindStringSubmatch(rest)
		if m == nil {
			return 0, fmt.Errorf("%q is not a span like 12h, 3d or 1w", s)
		}
		n, _ := strconv.ParseFloat(m[1], 64)
		total += time.Duration(n * float64(unit[m[2]]))
		rest = rest[len(m[0]):]
	}
	return total, nil
}

// BoardsConfig controls how boards are found and kept (see
// internal/boards).
type BoardsConfig struct {
	// Autosave is how often claudio looks at the workspaces and saves the
	// boards while it runs: a Go duration ("2m", "90s"). "off" turns the
	// automatic save off. Empty means DefaultAutosave.
	Autosave string `toml:"autosave,omitempty"`
	// MinSessions is how many claudio sessions alone on a workspace make
	// a board. 0 means DefaultMinSessions.
	MinSessions int `toml:"min_sessions,omitempty"`
	// AutoExpire: an auto board (one the user did not save) suspended or
	// closed this long is forgotten, as a span ("3d", "12h"); "0" keeps
	// them. Empty means DefaultAutoExpire.
	AutoExpire string `toml:"auto_expire,omitempty"`
}

// DefaultMinSessions is how many sessions make a board when the config
// says nothing.
const DefaultMinSessions = 2

// DefaultAutoExpire is how long an auto board stays suspended or closed
// before it is forgotten, when the config says nothing.
const DefaultAutoExpire = 3 * 24 * time.Hour

// MinSessionsForBoard is how many sessions alone on a workspace make a
// board: MinSessions, or the default when it is unset or below 1.
func (b BoardsConfig) MinSessionsForBoard() int {
	if b.MinSessions < 1 {
		return DefaultMinSessions
	}
	return b.MinSessions
}

// AutoExpireAfter is how long an auto board stays suspended or closed, 0
// when auto boards are never forgotten. A value that does not parse falls
// back to the default.
func (b BoardsConfig) AutoExpireAfter() time.Duration {
	if strings.TrimSpace(b.AutoExpire) == "" {
		return DefaultAutoExpire
	}
	d, err := ParseSpan(b.AutoExpire)
	if err != nil {
		return DefaultAutoExpire
	}
	return d
}

// DefaultAutosave is how often boards are saved when the config says
// nothing.
const DefaultAutosave = 2 * time.Minute

// minAutosave keeps a typo ("2s") from reading the window tree all the time.
const minAutosave = 30 * time.Second

// AutosaveEvery is the interval of the automatic save, 0 when it is off.
// A value that does not parse falls back to the default.
func (b BoardsConfig) AutosaveEvery() time.Duration {
	v := strings.ToLower(strings.TrimSpace(b.Autosave))
	switch v {
	case "":
		return DefaultAutosave
	case "off", "false", "no", "0":
		return 0
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return DefaultAutosave
	}
	if d < minAutosave {
		return minAutosave
	}
	return d
}

// TitlesConfig controls how claudio helps keep session titles current.
type TitlesConfig struct {
	// AskOnTicket: when the user types an issue key the session's title
	// lacks, Claude offers to add it. Nil means on.
	AskOnTicket *bool `toml:"ask_on_ticket,omitempty"`
}

// AsksOnTicket reports whether Claude offers a title on new issue keys.
func (t TitlesConfig) AsksOnTicket() bool { return t.AskOnTicket == nil || *t.AskOnTicket }

// ClientsConfig tells which client a session belongs to, from its folder.
type ClientsConfig struct {
	// Roots are folders whose direct children are clients:
	// "~/clientes/*" makes ~/clientes/acme/api a session of client "acme".
	// Only a trailing "/*" is supported.
	Roots []string `toml:"roots"`
	// Colors fixes a client's colour ("#7aa2f7"). Clients without an entry
	// get one from a fixed palette, chosen by name.
	Colors map[string]string `toml:"colors,omitempty"`
}

// NotifyConfig controls desktop notifications about session status.
type NotifyConfig struct {
	// Enabled turns notifications on. Nil means "not set", which is on:
	// a pointer so that an explicit `enabled = false` survives Load.
	Enabled *bool `toml:"enabled,omitempty"`
	// Command replaces notify-send. It is run without a shell, with the
	// title and the body as its last two arguments.
	Command []string `toml:"command,omitempty"`
}

// On reports whether notifications are enabled.
func (n NotifyConfig) On() bool { return n.Enabled == nil || *n.Enabled }

// NewConfig holds user-tunable defaults for the `:new` wizard. Today
// only the default base directory is configurable; future templates
// will plug in here (e.g. `default_template = "go-cli"`).
type NewConfig struct {
	// DefaultBase is the directory the wizard's "where do you want it"
	// step pre-fills when there's no cursor context to derive a base
	// from. Supports `~/` expansion. Empty falls back to $HOME.
	DefaultBase string `toml:"default_base,omitempty"`
}

type TerminalConfig struct {
	Name    string `toml:"name"`
	Command string `toml:"command,omitempty"`
	// SetTitle labels the window of every session claudio opens with the
	// project, the session title and a marker claudio uses to find the
	// window again. Nil means "not set", which is on.
	SetTitle *bool `toml:"set_title,omitempty"`
	// SetHeader gives every session window a header in its client's
	// colour, where the window manager supports it. Nil means on.
	SetHeader *bool `toml:"set_header,omitempty"`
}

// Headers reports whether session windows get a client header.
func (t TerminalConfig) Headers() bool { return t.SetHeader == nil || *t.SetHeader }

// LabelsWindows reports whether session windows get a title from claudio.
func (t TerminalConfig) LabelsWindows() bool { return t.SetTitle == nil || *t.SetTitle }

type ClaudeConfig struct {
	Bin string `toml:"bin"`
	// Token caps for the rate-limit gauge in the banner. These are
	// user-tunable estimates because Anthropic doesn't expose the actual
	// plan caps programmatically. Zero means "use defaults".
	Limit5h int64 `toml:"limit_5h,omitempty"`
	Limit7d int64 `toml:"limit_7d,omitempty"`
	// RemoteControl starts every session claudio launches with Remote
	// Control enabled, so it can be followed from claude.ai/code and the
	// mobile app. Off by default: it needs a claude.ai login and, on Team
	// and Enterprise plans, an owner to allow it.
	RemoteControl bool `toml:"remote_control,omitempty"`
}

const (
	// Reasonable default caps for the percentage gauge. Users on a different
	// plan can override in ~/.config/claudio/config.toml.
	defaultLimit5h int64 = 220_000_000
	defaultLimit7d int64 = 1_000_000_000
)

func Default() Config {
	return Config{
		Terminal: TerminalConfig{Name: ""},
		Claude: ClaudeConfig{
			Bin:     "claude",
			Limit5h: defaultLimit5h,
			Limit7d: defaultLimit7d,
		},
		New:     NewConfig{DefaultBase: "~/"},
		Clients: ClientsConfig{Roots: []string{"~/clientes/*"}},
	}
}

func Path() string {
	if v := os.Getenv("CLAUDIO_CONFIG"); v != "" {
		return v
	}
	return filepath.Join(pathutil.ConfigDir(), "config.toml")
}

// Load reads the config file. Returns Default() and os.ErrNotExist if missing.
func Load() (Config, error) {
	c := Default()
	p := Path()
	data, err := os.ReadFile(p)
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(data), &c); err != nil {
		return c, err
	}
	if c.Claude.Bin == "" {
		c.Claude.Bin = "claude"
	}
	if c.Claude.Limit5h <= 0 {
		c.Claude.Limit5h = defaultLimit5h
	}
	if c.Claude.Limit7d <= 0 {
		c.Claude.Limit7d = defaultLimit7d
	}
	return c, nil
}

func Save(c Config) error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := toml.NewEncoder(f)
	return enc.Encode(c)
}

// Exists reports whether a config file is present at Path().
func Exists() bool {
	_, err := os.Stat(Path())
	return err == nil
}

var ErrNoTerminal = errors.New("no terminal configured and none could be detected")
