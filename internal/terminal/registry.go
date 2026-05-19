package terminal

// Spec describes how to spawn a known terminal emulator running an arbitrary
// shell command. The returned argv is exec'd directly. The command is wrapped
// in `bash -c` upstream so any terminal that just exec's its trailing args
// works without per-terminal quoting.
type Spec struct {
	Name string
	Argv func(cmd string) []string
}

// Registry holds the built-in terminal specs. Keys must be lowercased binary
// names so detection can match against $PATH and env vars consistently.
var Registry = map[string]Spec{
	"ghostty": {Name: "ghostty", Argv: func(cmd string) []string {
		return []string{"ghostty", "-e", "bash", "-c", cmd}
	}},
	"kitty": {Name: "kitty", Argv: func(cmd string) []string {
		return []string{"kitty", "bash", "-c", cmd}
	}},
	"alacritty": {Name: "alacritty", Argv: func(cmd string) []string {
		return []string{"alacritty", "-e", "bash", "-c", cmd}
	}},
	"wezterm": {Name: "wezterm", Argv: func(cmd string) []string {
		return []string{"wezterm", "start", "--", "bash", "-c", cmd}
	}},
	"foot": {Name: "foot", Argv: func(cmd string) []string {
		return []string{"foot", "bash", "-c", cmd}
	}},
	"konsole": {Name: "konsole", Argv: func(cmd string) []string {
		return []string{"konsole", "-e", "bash", "-c", cmd}
	}},
	"gnome-terminal": {Name: "gnome-terminal", Argv: func(cmd string) []string {
		return []string{"gnome-terminal", "--", "bash", "-c", cmd}
	}},
	"xfce4-terminal": {Name: "xfce4-terminal", Argv: func(cmd string) []string {
		return []string{"xfce4-terminal", "--command", "bash -c " + shellSingleQuote(cmd)}
	}},
	"terminator": {Name: "terminator", Argv: func(cmd string) []string {
		return []string{"terminator", "-x", "bash", "-c", cmd}
	}},
	"tilix": {Name: "tilix", Argv: func(cmd string) []string {
		return []string{"tilix", "-e", "bash", "-c", cmd}
	}},
	"xterm": {Name: "xterm", Argv: func(cmd string) []string {
		return []string{"xterm", "-e", "bash", "-c", cmd}
	}},
	"st": {Name: "st", Argv: func(cmd string) []string {
		return []string{"st", "-e", "bash", "-c", cmd}
	}},
	"urxvt": {Name: "urxvt", Argv: func(cmd string) []string {
		return []string{"urxvt", "-e", "bash", "-c", cmd}
	}},
}

// Priority ordering used when probing $PATH if no terminal is configured.
var ProbeOrder = []string{
	"ghostty", "kitty", "alacritty", "wezterm", "foot",
	"konsole", "gnome-terminal", "xfce4-terminal", "terminator", "tilix",
	"urxvt", "xterm", "st",
}

func shellSingleQuote(s string) string {
	out := make([]byte, 0, len(s)+2)
	out = append(out, '\'')
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			out = append(out, []byte(`'\''`)...)
		} else {
			out = append(out, s[i])
		}
	}
	out = append(out, '\'')
	return string(out)
}
