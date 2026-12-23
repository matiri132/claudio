package tui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/matiri132/claudio/internal/artifacts"
	"github.com/matiri132/claudio/internal/domain"
	"github.com/matiri132/claudio/internal/pathutil"
)

// :artifacts — the files Claude created or edited in a session, read from
// its transcript. Enter opens one with the desktop's default application,
// e opens it in $EDITOR, f switches between documents and every file.

type artifactsLoadedMsg struct {
	sessionID string
	items     []artifacts.Artifact
	err       error
}

type artifactsOverlay struct {
	session  domain.SessionSummary
	all      []artifacts.Artifact
	docsOnly bool
	cursor   int
	loaded   bool
	err      error
}

func newArtifactsOverlay(s domain.SessionSummary) *artifactsOverlay {
	return &artifactsOverlay{session: s}
}

func (o *artifactsOverlay) Title() string {
	return ":artifacts  ▸  " + truncate(displayTitle(o.session), 60)
}

func (o *artifactsOverlay) Init() tea.Cmd {
	id, path := o.session.ID, o.session.FilePath
	return func() tea.Msg {
		items, err := artifacts.FromTranscript(path)
		return artifactsLoadedMsg{sessionID: id, items: items, err: err}
	}
}

func (o *artifactsOverlay) visible() []artifacts.Artifact {
	if !o.docsOnly {
		return o.all
	}
	var out []artifacts.Artifact
	for _, a := range o.all {
		if artifacts.IsDocument(a.Path) {
			out = append(out, a)
		}
	}
	return out
}

func (o *artifactsOverlay) current() *artifacts.Artifact {
	items := o.visible()
	if o.cursor < 0 || o.cursor >= len(items) {
		return nil
	}
	return &items[o.cursor]
}

// editorCommand is how `e` opens a file. Replaced in tests.
var editorCommand = func(path string) (tea.Cmd, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return nil, fmt.Errorf("set $EDITOR to open files from claudio")
	}
	// $EDITOR may carry arguments ("code -w"); the path is always its own
	// argument and nothing goes through a shell.
	fields := strings.Fields(editor)
	c := exec.Command(fields[0], append(fields[1:], path)...)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			return ResultMsg{Err: "editor: " + err.Error()}
		}
		return nil
	}), nil
}

// openArtifact is how Enter opens a file. Replaced in tests.
var openArtifact = artifacts.Open

func (o *artifactsOverlay) Update(msg tea.Msg) (Overlay, tea.Cmd) {
	switch m := msg.(type) {
	case artifactsLoadedMsg:
		if m.sessionID != o.session.ID {
			return o, nil
		}
		o.loaded, o.all, o.err = true, m.items, m.err
		o.cursor = 0
	case tea.KeyMsg:
		items := o.visible()
		switch m.String() {
		case "esc", "h", "q", "backspace":
			return nil, nil
		case "j", "down":
			if o.cursor < len(items)-1 {
				o.cursor++
			}
		case "k", "up":
			if o.cursor > 0 {
				o.cursor--
			}
		case "g", "home":
			o.cursor = 0
		case "G", "end":
			o.cursor = maxInt(0, len(items)-1)
		case "f":
			o.docsOnly = !o.docsOnly
			o.cursor = 0
		case "r":
			o.loaded = false
			return o, o.Init()
		case "enter", "l":
			a := o.current()
			if a == nil {
				return o, nil
			}
			path := a.Path
			return o, func() tea.Msg {
				if err := openArtifact(path); err != nil {
					return ResultMsg{Warn: "open: " + err.Error()}
				}
				return ResultMsg{Info: "opened " + filepath.Base(path)}
			}
		case "e":
			a := o.current()
			if a == nil {
				return o, nil
			}
			if _, err := os.Stat(a.Path); err != nil {
				return o, func() tea.Msg { return ResultMsg{Warn: "file no longer exists: " + filepath.Base(a.Path)} }
			}
			cmd, err := editorCommand(a.Path)
			if err != nil {
				return o, func() tea.Msg { return ResultMsg{Warn: err.Error()} }
			}
			return o, cmd
		}
	}
	return o, nil
}

// relTo shows a path relative to the session's directory when it is
// inside it, and with ~ otherwise.
func relTo(path, base string) string {
	if base != "" {
		if rel, err := filepath.Rel(base, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return pathutil.Display(path)
}

func (o *artifactsOverlay) View(width, height int) string {
	switch {
	case !o.loaded:
		return "  reading transcript…"
	case o.err != nil:
		return "  could not read the transcript: " + o.err.Error()
	}
	items := o.visible()
	filter := "all files"
	if o.docsOnly {
		filter = "documents only"
	}
	head := fmt.Sprintf("  %d of %d files  •  %s", len(items), len(o.all), filter)
	if len(o.all) == 0 {
		return head + "\n\n  Claude has not written or edited any file in this session."
	}
	if len(items) == 0 {
		return head + "\n\n  no documents among them — press f to show every file."
	}

	lines := []string{head, ""}
	rows := maxInt(1, height-len(lines))
	// Keep the cursor inside the window.
	first := 0
	if o.cursor >= rows {
		first = o.cursor - rows + 1
	}
	for i := first; i < len(items) && i < first+rows; i++ {
		a := items[i]
		pointer := "  "
		if i == o.cursor {
			pointer = "▸ "
		}
		state := " "
		if !a.Exists {
			state = "✗" // deleted or moved since Claude wrote it
		}
		age := "—"
		if !a.LastChange.IsZero() {
			age = humanAge(timeNow().Sub(a.LastChange))
		}
		ops := ""
		if a.Ops > 1 {
			ops = fmt.Sprintf(" ×%d", a.Ops)
		}
		left := fmt.Sprintf("%s%s %-12s ", pointer, state, a.Tool+ops)
		right := "  " + age
		room := maxInt(10, width-len([]rune(left))-len([]rune(right))-1)
		lines = append(lines, left+padRightVisual(truncate(relTo(a.Path, o.session.Cwd), room), room)+right)
	}
	return strings.Join(lines, "\n")
}

func (o *artifactsOverlay) HelpLine() string {
	return hintLine(ScopeArtifacts)
}

func init() {
	RegisterKeys(ScopeArtifacts,
		Binding{Keys: "↵", Hint: "open", Help: "open with the desktop's default application"},
		Binding{Keys: "e", Hint: "edit in $EDITOR", Help: "open in $EDITOR"},
		Binding{Keys: "f", Hint: "documents/all", Help: "only documents, or every file"},
		Binding{Keys: "r", Hint: "reload", Help: "read the transcript again"},
		Binding{Keys: "↑↓/jk", Hint: "nav", Help: "move; g/G first / last"},
		Binding{Keys: "esc", Hint: "back", Help: "close"},
	)
	RegisterCommand(Command{
		Names:   []string{"artifacts", "art"},
		Usage:   ":artifacts",
		Help:    "files Claude wrote or edited in the session under the cursor",
		Key:     "a",
		KeyHelp: "files Claude wrote or edited in the session",
		KeyHint: "files",
		Run: func(a *App, _ string) tea.Cmd {
			s := a.Sessions().CursorSession()
			if s == nil {
				a.Sessions().Warn(":artifacts needs a session under the cursor (open a project first)")
				return nil
			}
			return a.OpenOverlay(newArtifactsOverlay(*s))
		},
	})
}
