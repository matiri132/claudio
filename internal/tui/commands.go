package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Command is a `:verb` the user can type in command mode. Features add
// commands by calling RegisterCommand from an init() in their own file, so
// a new command never edits the dispatcher or the help card.
type Command struct {
	// Names are the verbs that trigger the command; the first one is the
	// canonical name shown in the help card.
	Names []string
	// Usage is the left column of the help card, e.g. ":artifacts".
	Usage string
	// Help is the one-line description in the help card.
	Help string
	// Key, when set, is a single key that runs the command with no
	// arguments from the project list and the session list.
	Key string
	// KeyHelp describes Key in the KEYS section of the help card.
	KeyHelp string
	// Run executes the command. rest is the text typed after the verb,
	// trimmed, with inner spacing preserved.
	Run func(a *App, rest string) tea.Cmd
}

var commandRegistry []Command

// reservedKeys are already bound by the built-in views. A registered
// command cannot claim one of them.
var reservedKeys = map[string]bool{
	"r": true, "l": true, "d": true, "c": true, "s": true, "j": true, "k": true,
	"h": true, "f": true, "y": true, "n": true, "+": true, "-": true, "?": true,
	":": true, "1": true, "2": true, "3": true, "4": true, "5": true, "6": true,
	"7": true, "8": true, "9": true, "enter": true, "esc": true, "backspace": true,
	"up": true, "down": true, "tab": true,
}

// builtinVerbs are handled by the switch in execCommand.
var builtinVerbs = map[string]bool{
	"q": true, "quit": true, "exit": true, "rename": true, "delete": true, "del": true,
	"rm": true, "trash": true, "roadmap": true, "move": true, "mv": true, "move-to": true,
	"moveto": true, "mt": true, "consolidate": true, "group": true, "new": true, "n": true,
	"starred": true, "stared": true, "star": true,
}

// RegisterCommand adds a command. It panics on a duplicate verb or key:
// registration happens in init(), so a clash is a programming error that
// must fail the build's first test run, not surface at runtime.
func RegisterCommand(c Command) {
	if len(c.Names) == 0 || c.Run == nil {
		panic("tui: RegisterCommand needs at least one name and a Run func")
	}
	for _, n := range c.Names {
		if builtinVerbs[n] || lookupCommand(n) != nil {
			panic(fmt.Sprintf("tui: command %q registered twice", n))
		}
	}
	if c.Key != "" {
		if reservedKeys[c.Key] || lookupKey(c.Key) != nil {
			panic(fmt.Sprintf("tui: key %q for :%s is already bound", c.Key, c.Names[0]))
		}
	}
	commandRegistry = append(commandRegistry, c)
}

func lookupCommand(verb string) *Command {
	for i := range commandRegistry {
		for _, n := range commandRegistry[i].Names {
			if n == verb {
				return &commandRegistry[i]
			}
		}
	}
	return nil
}

func lookupKey(key string) *Command {
	for i := range commandRegistry {
		if commandRegistry[i].Key == key {
			return &commandRegistry[i]
		}
	}
	return nil
}

// restOf returns what follows the verb in a command line, trimmed.
func restOf(line string) string {
	parts := strings.SplitN(strings.TrimSpace(line), " ", 2)
	if len(parts) < 2 {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// registeredHelpLines returns the help-card rows of the registered
// commands and of their keys, in registration order.
func registeredHelpLines() (cmds, keys []string) {
	for _, c := range commandRegistry {
		usage := c.Usage
		if usage == "" {
			usage = ":" + c.Names[0]
		}
		cmds = append(cmds, labelLine("  "+usage, c.Help))
		if c.Key != "" {
			desc := c.KeyHelp
			if desc == "" {
				desc = c.Help
			}
			keys = append(keys, labelLine("  "+c.Key, desc))
		}
	}
	return cmds, keys
}

func init() {
	RegisterCommand(Command{
		Names: []string{"help"},
		Usage: ":help",
		Help:  "this help (same as ?)",
		Run: func(a *App, _ string) tea.Cmd {
			a.sessions.ToggleHelp()
			return nil
		},
	})
}
