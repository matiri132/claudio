// Package roadmap parses claudio's BACKLOG.md into structured items
// the TUI can render as an interactive list with flag + upvote
// affordances. The parser is intentionally tolerant: it handles the
// `## Section` / `- **Title** — body` shape used today and gracefully
// degrades on plain bullets without a bold title.
package roadmap

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Item is a single backlog entry. ID is a stable hash of the title so
// metadata (flags, upvotes) survives reorderings of the file. Body
// merges continuation lines so the UI can render the full description
// in a single field.
type Item struct {
	ID         string // 12 hex chars of SHA-256(lowercase trimmed title)
	Section    string // last `## ...` header seen before this bullet
	Title      string // text inside the `**bold**` markers (or full bullet if none)
	Body       string // continuation text after the title, joined into one line
	LineNum    int    // 1-based; used by the UI to label where in the file the item lives
	SourcePath string // resolved path to BACKLOG.md
}

// DefaultPath resolves the BACKLOG.md location used at runtime, with
// fallbacks suitable for both repo-local development and a future
// system-installed package layout.
//
// Lookup order:
//  1. $CLAUDIO_BACKLOG (full path override)
//  2. ./BACKLOG.md (cwd — works when running from the repo)
//  3. <bin-dir>/BACKLOG.md (binary sibling)
//  4. /usr/share/claudio/BACKLOG.md (system install)
//
// Returns the last candidate even if it doesn't exist; callers Stat
// the result to detect "no backlog file" cleanly.
func DefaultPath() string {
	if v := os.Getenv("CLAUDIO_BACKLOG"); v != "" {
		return v
	}
	if _, err := os.Stat("BACKLOG.md"); err == nil {
		abs, _ := filepath.Abs("BACKLOG.md")
		return abs
	}
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "BACKLOG.md")
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/usr/share/claudio/BACKLOG.md"
}

// Load reads and parses the BACKLOG.md at path. Returns an empty slice
// (no error) when the file is missing — the UI surfaces "no backlog
// file" by checking len(items) == 0 + the source path.
func Load(path string) ([]Item, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return parse(string(raw), path), nil
}

var (
	headerRe    = regexp.MustCompile(`^##\s+(.+?)\s*$`)
	bulletBold  = regexp.MustCompile(`^-\s+\*\*([^*]+)\*\*(?:\s*[—-]\s*(.+))?\s*$`)
	bulletCode  = regexp.MustCompile("^-\\s+`([^`]+)`(?:\\s*[—-]\\s*(.+))?\\s*$")
	bulletPlain = regexp.MustCompile(`^-\s+(.+?)\s*$`)
)

// parse walks the file line by line, maintaining a "current section"
// and "in-progress item" state. A new bullet (or a blank line) ends
// the current item; continuation lines that start with two spaces of
// indentation extend its body.
func parse(content, srcPath string) []Item {
	var items []Item
	var section string
	var current *Item

	flush := func() {
		if current != nil {
			items = append(items, *current)
			current = nil
		}
	}

	for i, line := range strings.Split(content, "\n") {
		// Section header
		if m := headerRe.FindStringSubmatch(line); m != nil {
			flush()
			section = strings.TrimSpace(m[1])
			continue
		}
		// Bulleted item with bold title (canonical form)
		if m := bulletBold.FindStringSubmatch(line); m != nil {
			flush()
			title := strings.TrimSpace(m[1])
			body := strings.TrimSpace(m[2])
			current = &Item{
				ID:         hashID(title),
				Section:    section,
				Title:      title,
				Body:       body,
				LineNum:    i + 1,
				SourcePath: srcPath,
			}
			continue
		}
		// Bulleted item with `code` as the title — used in BACKLOG.md
		// for status-field bullets where the field name is the natural
		// identifier (e.g. "- `cost.total_cost_usd` — dollars spent…").
		if m := bulletCode.FindStringSubmatch(line); m != nil {
			flush()
			title := strings.TrimSpace(m[1])
			body := strings.TrimSpace(m[2])
			current = &Item{
				ID:         hashID(title),
				Section:    section,
				Title:      title,
				Body:       body,
				LineNum:    i + 1,
				SourcePath: srcPath,
			}
			continue
		}
		// Plain bullet (no bold title) — title falls back to the bullet text
		if strings.HasPrefix(line, "- ") {
			if m := bulletPlain.FindStringSubmatch(line); m != nil {
				flush()
				text := strings.TrimSpace(m[1])
				current = &Item{
					ID:         hashID(text),
					Section:    section,
					Title:      truncTitle(text, 60),
					Body:       text,
					LineNum:    i + 1,
					SourcePath: srcPath,
				}
				continue
			}
		}
		// Continuation line (2-space indent and non-empty)
		if current != nil && strings.HasPrefix(line, "  ") {
			text := strings.TrimSpace(line)
			if text != "" {
				if current.Body != "" {
					current.Body += " "
				}
				current.Body += text
			}
			continue
		}
		// Blank line or section break ends the current item
		if strings.TrimSpace(line) == "" {
			flush()
		}
	}
	flush()
	return items
}

func hashID(s string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(s))))
	return fmt.Sprintf("%x", h[:6])
}

func truncTitle(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
