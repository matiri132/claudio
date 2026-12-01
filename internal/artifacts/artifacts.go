// Package artifacts lists the files Claude created or edited during a
// session, as recorded in the session's transcript.
//
// The transcript is the only source: nothing here watches the filesystem,
// so a file changed by a Bash command (sed, a code generator, git) is not an
// artifact. Only the file-writing tools are.
package artifacts

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/transcript"
)

// Artifact is one file a session wrote, with every operation on it folded
// into a single record.
type Artifact struct {
	Path       string    // absolute, filepath.Clean'ed
	Tool       string    // tool of the most recent successful operation: Write, Edit, MultiEdit, NotebookEdit
	Ops        int       // number of successful or still-pending operations on this path
	LastChange time.Time // timestamp of the most recent one (zero if the line had none)
	Exists     bool      // os.Stat succeeded at extraction time
}

// pathKeys maps each file-writing tool to the input key that holds its
// target. Any tool not listed here is not considered a writer.
var pathKeys = map[string]string{
	"Write":        "file_path",
	"Edit":         "file_path",
	"MultiEdit":    "file_path",
	"NotebookEdit": "notebook_path",
}

type operation struct {
	id   string
	path string
	tool string
	at   time.Time
}

// FromTranscript returns the artifacts of the transcript at path, most
// recent change first (ties broken by Path ascending so the order is
// deterministic).
func FromTranscript(path string) ([]Artifact, error) {
	var (
		ops    []operation
		failed = map[string]bool{}
	)
	err := transcript.Scan(path, func(e transcript.Entry) error {
		if e.Message == nil {
			return nil
		}
		for _, b := range e.Message.Blocks {
			switch b.Type {
			case transcript.BlockToolUse:
				key, ok := pathKeys[b.Name]
				if !ok {
					continue
				}
				p := resolve(b.InputString(key), e.Cwd)
				if p == "" {
					continue
				}
				ops = append(ops, operation{id: b.ID, path: p, tool: b.Name, at: e.Timestamp})
			case transcript.BlockToolResult:
				if b.IsError && b.ToolUseID != "" {
					failed[b.ToolUseID] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	// The projects directory holds Claude's own memory and transcripts;
	// showing those as the session's output would be noise.
	own := filepath.Join(pathutil.ClaudeDir(), "projects")

	// Results follow their tool_use in the file, so failures can only be
	// applied once the whole transcript has been read. Operations are in
	// file order, which is chronological: the last one kept for a path is
	// its most recent.
	byPath := map[string]*Artifact{}
	for _, op := range ops {
		if failed[op.id] || under(op.path, own) {
			continue
		}
		a := byPath[op.path]
		if a == nil {
			a = &Artifact{Path: op.path}
			byPath[op.path] = a
		}
		a.Ops++
		a.Tool = op.tool
		a.LastChange = op.at
	}

	var out []Artifact
	for _, a := range byPath {
		_, statErr := os.Stat(a.Path)
		a.Exists = statErr == nil
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastChange.Equal(out[j].LastChange) {
			return out[i].LastChange.After(out[j].LastChange)
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// resolve turns the path of a tool call into a clean absolute path, or ""
// when that is not possible. A relative path without a cwd is dropped
// rather than resolved against claudio's own working directory, which has
// nothing to do with the session's.
func resolve(p, cwd string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		if !filepath.IsAbs(cwd) {
			return ""
		}
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// under reports whether p is dir or lies inside it.
func under(p, dir string) bool {
	if !filepath.IsAbs(dir) {
		// No resolvable home: there is no projects directory to exclude.
		return false
	}
	dir = filepath.Clean(dir)
	return p == dir || strings.HasPrefix(p, dir+string(filepath.Separator))
}

var documentExts = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".pdf": true,
	".html": true, ".htm": true, ".docx": true, ".xlsx": true,
	".pptx": true, ".csv": true, ".png": true, ".jpg": true,
	".jpeg": true, ".svg": true, ".ipynb": true,
}

// IsDocument reports whether the path looks like something a person reads
// rather than source code: .md .markdown .txt .pdf .html .htm .docx .xlsx
// .pptx .csv .png .jpg .jpeg .svg .ipynb (case-insensitive).
func IsDocument(path string) bool {
	return documentExts[strings.ToLower(filepath.Ext(path))]
}

// OpenCommand returns the argv that opens path with the desktop's default
// application: {"xdg-open", path}. The path is always its own argv
// element; nothing goes through a shell.
func OpenCommand(path string) []string {
	return []string{"xdg-open", path}
}

// start launches argv without waiting for it. It is a variable so tests
// can observe the argv instead of launching a real program.
var start = func(argv []string) error {
	if len(argv) == 0 {
		return errors.New("artifacts: empty command")
	}
	// Stdin, Stdout and Stderr stay nil (the null device): the viewer must
	// not draw over the TUI or read its keystrokes.
	cmd := exec.Command(argv[0], argv[1:]...)
	// Its own session, so closing claudio's terminal does not take the
	// viewer down with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap the child when it ends so it does not linger as a zombie.
	go func() { _ = cmd.Wait() }()
	return nil
}

// Open runs OpenCommand(path) detached (does not wait, no stdio). Returns
// an error if xdg-open is not in PATH or the file does not exist.
func Open(path string) error {
	// Checked here because xdg-open reports a missing file only through
	// its exit status, which a detached start never sees.
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("artifacts: open: %w", err)
	}
	if err := start(OpenCommand(path)); err != nil {
		return fmt.Errorf("artifacts: open %s: %w", path, err)
	}
	return nil
}
