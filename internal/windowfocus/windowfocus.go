// Package windowfocus labels the terminal window of a session and brings
// that window to the front later.
//
// Finding "the window where session X runs" from the outside is not
// possible in general: a terminal emulator such as terminator is one
// process that owns every window, and emulators do not reliably export the
// X11 window id to the programs they run. So the session is made findable
// instead: when claudio opens a session, the window title gets a label that
// ends in a short marker derived from the session id, and focusing is
// "focus the window whose title contains that marker".
//
// It only works for sessions opened from claudio, and only where the
// desktop lets a program focus another window: i3, sway, Hyprland, and any
// X11 window manager through xdotool.
package windowfocus

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Marker is the tag at the end of a window title that identifies a
// session: "[1a2b3c4d]", from the first eight characters of its id.
func Marker(sessionID string) string {
	id := strings.ToLower(sessionID)
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, id)
	if len(clean) > 8 {
		clean = clean[:8]
	}
	if clean == "" {
		return ""
	}
	return "[" + clean + "]"
}

// Sanitize makes text safe to place in a window title. Titles are written
// to the terminal inside an escape sequence, and a session title is text a
// model wrote: control characters (ESC, BEL, newlines) are removed so it
// cannot end the sequence early and smuggle in another one.
func Sanitize(s string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			return -1
		case r == utf8.RuneError:
			// Invalid UTF-8, which is how a raw 8-bit control byte such
			// as 0x9b (CSI) shows up here.
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(clean), " ")
}

// maxLabel keeps the readable part of a label short enough for a title bar
// or a workspace bar; the marker is always kept whole.
const maxLabel = 80

// Label builds the window title of a session:
//
//	acme-api · ACME-118 nightly ETL retries [1a2b3c4d]
//
// The project comes first because it is what tells windows apart at a
// glance; the title follows when the session has one.
func Label(project, title, sessionID string) string {
	project, title = Sanitize(project), Sanitize(title)
	text := project
	if title != "" && title != "(untitled)" {
		if text != "" {
			text += " · "
		}
		text += title
	}
	if r := []rune(text); len(r) > maxLabel {
		text = strings.TrimSpace(string(r[:maxLabel-1])) + "…"
	}
	marker := Marker(sessionID)
	switch {
	case text == "":
		return marker
	case marker == "":
		return text
	}
	return text + " " + marker
}

// TitleSequence is the escape sequence that sets a terminal window's title
// (OSC 2), understood by every common emulator.
func TitleSequence(label string) string {
	return "\x1b]2;" + Sanitize(label) + "\x07"
}

// ErrUnsupported means no supported way to focus a window was found on
// this desktop.
var ErrUnsupported = errors.New("no supported window manager tool found (i3-msg, swaymsg, hyprctl or xdotool)")

// ErrNotFound means the tools work but no window carries the marker: the
// session was not opened from claudio, or something replaced its title.
var ErrNotFound = errors.New("no window is labelled with this session")

// Runner runs a command and returns its combined output.
type Runner func(name string, args ...string) (string, error)

// Env is what Focus needs to know about the desktop. The zero value is not
// useful; use SystemEnv.
type Env struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
	Run      Runner
}

// SystemEnv is the real desktop.
func SystemEnv() Env {
	return Env{
		Getenv:   os.Getenv,
		LookPath: exec.LookPath,
		Run: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		},
	}
}

func (e Env) has(tool string) bool {
	_, err := e.LookPath(tool)
	return err == nil
}

// Focus brings the window labelled with sessionID to the front and returns
// the tool that did it. On i3 and sway this also switches to the workspace
// the window is on.
func Focus(e Env, sessionID string) (tool string, err error) {
	marker := Marker(sessionID)
	if marker == "" {
		return "", ErrNotFound
	}
	// The marker as a regular expression: its brackets are literal.
	pattern := regexp.QuoteMeta(marker)
	desktop := strings.ToLower(e.Getenv("XDG_CURRENT_DESKTOP"))

	switch {
	case (e.Getenv("I3SOCK") != "" || strings.Contains(desktop, "i3")) && e.has("i3-msg"):
		return "i3-msg", ipcFocus(e, "i3-msg", pattern)
	case (e.Getenv("SWAYSOCK") != "" || strings.Contains(desktop, "sway")) && e.has("swaymsg"):
		return "swaymsg", ipcFocus(e, "swaymsg", pattern)
	case e.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" && e.has("hyprctl"):
		out, runErr := e.Run("hyprctl", "dispatch", "focuswindow", "title:"+pattern)
		if runErr != nil || !strings.Contains(out, "ok") {
			return "hyprctl", ErrNotFound
		}
		return "hyprctl", nil
	case e.Getenv("DISPLAY") != "" && e.has("xdotool"):
		out, runErr := e.Run("xdotool", "search", "--name", pattern)
		ids := strings.Fields(out)
		if runErr != nil || len(ids) == 0 {
			return "xdotool", ErrNotFound
		}
		// The last id is the most recently mapped window with that title.
		if _, runErr := e.Run("xdotool", "windowactivate", ids[len(ids)-1]); runErr != nil {
			return "xdotool", fmt.Errorf("xdotool could not activate the window: %w", runErr)
		}
		return "xdotool", nil
	}
	return "", ErrUnsupported
}

// ipcFocus focuses by title through the i3 / sway IPC, which share the
// command syntax and the JSON reply.
func ipcFocus(e Env, tool, pattern string) error {
	// Criteria values are quoted strings where \ and " are escaped.
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(pattern)
	out, _ := e.Run(tool, `[title="`+quoted+`"] focus`)
	if strings.Contains(out, `"success":true`) || strings.Contains(out, `"success": true`) {
		return nil
	}
	return ErrNotFound
}
