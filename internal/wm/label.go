// Window titles: the label claudio writes on a session window and the
// marker inside it that identifies the session.
package wm

import (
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

// MarkerIn is the marker at the end of a window title, "" when the title
// does not end with one.
func MarkerIn(title string) string {
	title = strings.TrimSpace(title)
	i := strings.LastIndexByte(title, '[')
	if i < 0 || !strings.HasSuffix(title, "]") {
		return ""
	}
	m := title[i:]
	if Marker(m) != m {
		return ""
	}
	return m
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
