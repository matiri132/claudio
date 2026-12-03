// Package sessionlabel builds what identifies a session at a glance: its
// client, with the client's colour, its tickets and its summary. The same
// label feeds the header of the session window (through internal/wm) and
// the badge claudio's status line script shows inside Claude Code.
package sessionlabel

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/config"
	"github.com/matiri132/claudio/internal/pathutil"
	"github.com/matiri132/claudio/internal/titles"
	"github.com/matiri132/claudio/internal/wm"
)

// Label identifies one session.
type Label struct {
	Client  clients.Client
	Tickets []string
	Summary string
}

// Build resolves the client of dir (project is the fallback name) and
// splits title into tickets and summary. chosen holds the colours set from
// claudio with :color.
func Build(cfg config.ClientsConfig, chosen map[string]string, dir, project, title string) Label {
	title = titles.Normalize(title)
	if title == "(untitled)" {
		title = ""
	}
	tickets, summary := titles.Parse(title)
	return Label{Client: clients.Resolve(cfg, chosen, dir, project), Tickets: tickets, Summary: summary}
}

// Decoration is the window header: the client in bold, then the tickets
// and the summary.
func (l Label) Decoration() wm.Decoration {
	text := strings.Join(l.Tickets, " ")
	if l.Summary != "" {
		if text != "" {
			text += "  "
		}
		text += l.Summary
	}
	return wm.Decoration{
		Label:      strings.ToUpper(l.Client.Name),
		Text:       text,
		Background: l.Client.Background,
		Foreground: l.Client.Foreground,
	}
}

// Badge is the short text of the status line badge: client and main ticket.
func (l Label) Badge() string {
	b := strings.ToUpper(l.Client.Name)
	if len(l.Tickets) > 0 {
		b += " · " + l.Tickets[0]
	}
	return b
}

// Key changes whenever anything visible in the label changes.
func (l Label) Key() string {
	d := l.Decoration()
	return strings.Join([]string{d.Label, d.Text, d.Background, d.Foreground}, "\x00")
}

// Dir holds one label file per session, read by the status line script.
func Dir() string { return filepath.Join(pathutil.CacheDir(), "labels") }

type statusFile struct {
	Badge string `json:"badge"`
	BG    string `json:"bg"`
	FG    string `json:"fg"`
}

func validID(id string) bool {
	return id != "" && !strings.ContainsAny(id, `/\`) && !strings.HasPrefix(id, ".")
}

// WriteStatus stores the badge of a session for the status line script.
func WriteStatus(sessionID string, l Label) error {
	if !validID(sessionID) {
		return errors.New("invalid session id")
	}
	data, err := json.Marshal(statusFile{Badge: titles.Normalize(l.Badge()), BG: l.Client.Background, FG: l.Client.Foreground})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(Dir(), ".label-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(Dir(), sessionID+".json"))
}

// decorateTries and decorateWait cover a window that the window manager has
// not registered yet when claudio run starts inside it.
var (
	decorateTries = 5
	decorateWait  = 150 * time.Millisecond
)

// Decorate gives the session's window its header. It is a no-op returning
// nil on window managers without headers.
func Decorate(m wm.Manager, sessionID string, l Label) error {
	d, ok := m.(wm.Decorator)
	if !ok {
		return nil
	}
	var err error
	for i := 0; i < decorateTries; i++ {
		if err = d.Decorate(wm.ForSession(sessionID), l.Decoration()); !errors.Is(err, wm.ErrNotFound) {
			return err
		}
		time.Sleep(decorateWait)
	}
	return err
}
