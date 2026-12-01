// Package commands stores shell commands the user wants one keystroke
// away: `aws sso login --profile $AWS_PROFILE`, `terraform plan`, `make
// test`. A command is global (offered everywhere) or belongs to a project
// (offered in that directory and below).
//
// They live in their own hand-editable file, commands.toml, next to
// claudio's config. Commands are plain shell text written by the user and
// are run through the user's shell; nothing else ever writes to that file.
package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/matiri132/claudio/internal/pathutil"
)

// Command is one saved command.
type Command struct {
	Name    string `toml:"name"`
	Run     string `toml:"run"`
	Project string `toml:"project,omitempty"` // absolute path; empty = global
}

// Global reports whether the command is offered everywhere.
func (c Command) Global() bool { return c.Project == "" }

type file struct {
	Commands []Command `toml:"command"`
}

// Path is the commands file.
func Path() string { return filepath.Join(pathutil.ConfigDir(), "commands.toml") }

// Template is written when the file is first opened for editing.
const Template = `# claudio saved commands. Run them with :cmd inside claudio.
#
# A command without "project" is global. With "project" it is offered in
# that directory and the ones below it.
#
# Commands run in a new terminal, in the directory of the project or
# session under the cursor, through your shell. Do not write secrets here:
# refer to environment variables by name ($AWS_PROFILE).
#
# [[command]]
# name = "sso login"
# run = "aws sso login --profile $AWS_PROFILE"
#
# [[command]]
# name = "plan"
# run = "terraform plan"
# project = "/home/me/git/acme-infra"
`

// Load reads the commands file. A missing file is an empty list.
func Load() ([]Command, error) {
	data, err := os.ReadFile(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var f file
	if _, err := toml.Decode(string(data), &f); err != nil {
		return nil, fmt.Errorf("%s: %w", Path(), err)
	}
	out := make([]Command, 0, len(f.Commands))
	for _, c := range f.Commands {
		c.Name = strings.TrimSpace(c.Name)
		c.Run = strings.TrimSpace(c.Run)
		c.Project = expandHome(strings.TrimSpace(c.Project))
		if c.Name == "" || c.Run == "" {
			continue // an incomplete entry is skipped, not fatal
		}
		out = append(out, c)
	}
	return out, nil
}

func expandHome(p string) string {
	if p == "~" {
		return pathutil.Home()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(pathutil.Home(), p[2:])
	}
	if p != "" {
		return filepath.Clean(p)
	}
	return p
}

// EnsureFile creates the commands file with the commented template when it
// does not exist, so "edit" always has something to open.
func EnsureFile() error {
	if _, err := os.Stat(Path()); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(Path(), []byte(Template), 0o600)
}

// For returns the commands offered in dir: the ones of the projects that
// contain it, most specific project first, then the global ones. Within a
// scope the file order is kept.
func For(all []Command, dir string) []Command {
	dir = filepath.Clean(dir)
	var scoped, global []Command
	for _, c := range all {
		switch {
		case c.Global():
			global = append(global, c)
		case dir != "." && (dir == c.Project || strings.HasPrefix(dir, c.Project+string(filepath.Separator))):
			scoped = append(scoped, c)
		}
	}
	sort.SliceStable(scoped, func(i, j int) bool { return len(scoped[i].Project) > len(scoped[j].Project) })
	return append(scoped, global...)
}

// Add appends a command to the file. Comments and formatting already in
// the file are preserved: the new entry is appended as text rather than
// re-encoding everything. A command with the same name in the same scope
// is an error.
func Add(c Command) error {
	c.Name, c.Run = strings.TrimSpace(c.Name), strings.TrimSpace(c.Run)
	if c.Name == "" || c.Run == "" {
		return errors.New("a command needs a name and something to run")
	}
	if strings.ContainsAny(c.Name, "\n\r") || strings.ContainsAny(c.Run, "\n\r") {
		return errors.New("name and command must be a single line")
	}
	all, err := Load()
	if err != nil {
		return err
	}
	for _, e := range all {
		if e.Name == c.Name && e.Project == c.Project {
			return fmt.Errorf("a command named %q already exists in that scope", c.Name)
		}
	}
	if err := EnsureFile(); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("\n[[command]]\n")
	fmt.Fprintf(&b, "name = %s\n", tomlString(c.Name))
	fmt.Fprintf(&b, "run = %s\n", tomlString(c.Run))
	if c.Project != "" {
		fmt.Fprintf(&b, "project = %s\n", tomlString(c.Project))
	}
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(b.String())
	return err
}

// tomlString encodes s as a TOML basic string.
func tomlString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\t", `\t`)
	return `"` + r.Replace(s) + `"`
}

// Script returns the shell script that runs c in dir inside a terminal:
// it prints what it runs, runs it through the user's login shell, reports
// the exit code and waits for Enter so the output can be read.
func Script(c Command, dir string) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	return `cd ` + q(dir) + ` || { echo "[claudio] cannot enter ` + strings.ReplaceAll(dir, `"`, `\"`) + `"; sleep 5; exit 2; }
printf '\033[2m$ %s\033[0m\n\n' ` + q(c.Run) + `
"${SHELL:-/bin/sh}" -lc ` + q(c.Run) + `
code=$?
echo
if [ "$code" -eq 0 ]; then printf '\033[2m[done]\033[0m '; else printf '[exit %d] ' "$code"; fi
printf 'press Enter to close... '
read _
exit $code
`
}
