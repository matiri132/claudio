package terminal

// Spec describes how to spawn a known terminal emulator running an arbitrary
// shell command. The returned argv is exec'd directly. The command is wrapped
// in `bash -c` upstream so any terminal that just exec's its trailing args
// works without per-terminal quoting.
type Spec struct {
	Name string
	Argv func(cmd string) []string
	// Role, when set, returns the arguments that make the emulator set
	// WM_WINDOW_ROLE on the new window. They go right after the binary.
	// The window manager uses the role to find and arrange session windows
	// (internal/wm). Only emulators whose option was verified have one.
	Role func(role string) []string
}

// Registry holds the built-in terminal specs. Keys must be lowercased binary
// names so detection can match against $PATH and env vars consistently.
//
// Every bash invocation is `bash --noprofile --norc -c <cmd>` so the new
// terminal does NOT source /etc/profile, /etc/bash.bashrc, ~/.bashrc,
// ~/.bash_profile, etc. — those frequently print env vars, banners, or
// other noise that clutters the claude session before its first prompt.
// PATH is inherited from claudio's own process (which is itself launched
// from a normal user shell), so claude remains discoverable.
var bashArgs = []string{"bash", "--noprofile", "--norc", "-c"}

var Registry = map[string]Spec{
	"ghostty": {Name: "ghostty", Argv: func(cmd string) []string {
		return append([]string{"ghostty", "-e"}, append(bashArgs, cmd)...)
	}},
	"kitty": {Name: "kitty", Argv: func(cmd string) []string {
		return append([]string{"kitty"}, append(bashArgs, cmd)...)
	}},
	"alacritty": {Name: "alacritty", Argv: func(cmd string) []string {
		return append([]string{"alacritty", "-e"}, append(bashArgs, cmd)...)
	}},
	"wezterm": {Name: "wezterm", Argv: func(cmd string) []string {
		return append([]string{"wezterm", "start", "--"}, append(bashArgs, cmd)...)
	}},
	"foot": {Name: "foot", Argv: func(cmd string) []string {
		return append([]string{"foot"}, append(bashArgs, cmd)...)
	}},
	"konsole": {Name: "konsole", Argv: func(cmd string) []string {
		return append([]string{"konsole", "-e"}, append(bashArgs, cmd)...)
	}},
	"gnome-terminal": {Name: "gnome-terminal", Argv: func(cmd string) []string {
		return append([]string{"gnome-terminal", "--"}, append(bashArgs, cmd)...)
	}},
	"xfce4-terminal": {Name: "xfce4-terminal", Argv: func(cmd string) []string {
		// xfce4-terminal's --command takes a single string, so the bash
		// invocation needs to be quoted into one shell arg.
		inner := "bash --noprofile --norc -c " + shellSingleQuote(cmd)
		return []string{"xfce4-terminal", "--command", inner}
	}},
	"terminator": {Name: "terminator", Argv: func(cmd string) []string {
		return append([]string{"terminator", "-x"}, append(bashArgs, cmd)...)
	}, Role: func(role string) []string {
		// -r sets WM_WINDOW_ROLE; it is honoured also when the window is
		// opened through an already running terminator.
		return []string{"-r", role}
	}},
	"tilix": {Name: "tilix", Argv: func(cmd string) []string {
		return append([]string{"tilix", "-e"}, append(bashArgs, cmd)...)
	}},
	"xterm": {Name: "xterm", Argv: func(cmd string) []string {
		return append([]string{"xterm", "-e"}, append(bashArgs, cmd)...)
	}},
	"st": {Name: "st", Argv: func(cmd string) []string {
		return append([]string{"st", "-e"}, append(bashArgs, cmd)...)
	}},
	"urxvt": {Name: "urxvt", Argv: func(cmd string) []string {
		return append([]string{"urxvt", "-e"}, append(bashArgs, cmd)...)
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
