package wm

import (
	"strings"
	"testing"
)

func TestMarker(t *testing.T) {
	cases := map[string]string{
		"11111111-1111-4111-8111-111111111111": "[11111111]",
		"1A2B3c4d-ffff":                        "[1a2b3c4d]",
		"abc":                                  "[abc]",
		"":                                     "",
		"../../x":                              "[x]",
	}
	for in, want := range cases {
		if got := Marker(in); got != want {
			t.Errorf("Marker(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLabel(t *testing.T) {
	const id = "1a2b3c4d-0000-4000-8000-000000000000"
	cases := []struct{ project, title, want string }{
		{"acme-api", "ACME-118 nightly ETL retries", "acme-api · ACME-118 nightly ETL retries [1a2b3c4d]"},
		{"acme-api", "", "acme-api [1a2b3c4d]"},
		{"acme-api", "(untitled)", "acme-api [1a2b3c4d]"},
		{"", "only a title", "only a title [1a2b3c4d]"},
		{"", "", "[1a2b3c4d]"},
	}
	for _, c := range cases {
		if got := Label(c.project, c.title, id); got != c.want {
			t.Errorf("Label(%q, %q) = %q, want %q", c.project, c.title, got, c.want)
		}
	}
	long := Label("acme-api", strings.Repeat("very long title ", 20), id)
	if !strings.HasSuffix(long, "… [1a2b3c4d]") || len([]rune(long)) > maxLabel+len(" [1a2b3c4d]") {
		t.Errorf("long label not cut before the marker: %q (%d runes)", long, len([]rune(long)))
	}
}

// A title is model-written text placed inside an escape sequence. It must
// not be able to end that sequence and start another.
func TestTitleSequenceCannotBeEscaped(t *testing.T) {
	evil := "ok\x07\x1b]52;c;ZXZpbA==\x07 \x1b[31mred\nline\x9b2J"
	seq := TitleSequence(evil)
	if !strings.HasPrefix(seq, "\x1b]2;") || !strings.HasSuffix(seq, "\x07") {
		t.Fatalf("not an OSC 2 sequence: %q", seq)
	}
	inner := seq[len("\x1b]2;") : len(seq)-1]
	for _, r := range inner {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("control character %U survived inside the title: %q", r, inner)
		}
	}
	if inner != "ok]52;c;ZXZpbA== [31mred line2J" {
		t.Errorf("sanitized title = %q", inner)
	}
}
