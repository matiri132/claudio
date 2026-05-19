package metadata

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Entry holds per-project user overrides. Only Name is honored today; the
// other fields are reserved for future extensions (notes, tagging, color)
// so the on-disk schema can grow without migrations.
type Entry struct {
	Name  string `toml:"name,omitempty"`
	Notes string `toml:"notes,omitempty"`
	Tag   string `toml:"tag,omitempty"`
}

// Store is the in-memory view of ~/.config/ctui/projects.toml.
// Keyed by canonical project path (the Group.Path produced by domain).
type Store struct {
	entries map[string]Entry
}

type fileSchema struct {
	Projects map[string]Entry `toml:"projects"`
}

func Path() string {
	if v := os.Getenv("CTUI_METADATA"); v != "" {
		return v
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ctui", "projects.toml")
}

// Load reads projects.toml. Returns an empty store if the file is missing
// (first run is fine) or unparseable (the user keeps editing their config
// shouldn't crash the TUI — we log and start fresh).
func Load() (*Store, error) {
	s := &Store{entries: map[string]Entry{}}
	data, err := os.ReadFile(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	var fs fileSchema
	if _, err := toml.Decode(string(data), &fs); err != nil {
		return s, err
	}
	if fs.Projects != nil {
		s.entries = fs.Projects
	}
	return s, nil
}

// Save writes the current entries to disk. Idempotent and atomic-ish: writes
// to a temp file in the same dir and renames over the target.
func (s *Store) Save() error {
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".projects.*.toml.tmp")
	if err != nil {
		return err
	}
	enc := toml.NewEncoder(tmp)
	if err := enc.Encode(fileSchema{Projects: s.entries}); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// DisplayName returns the override name for path, or fallback if no override
// exists. Pass FriendlyName(path) as fallback at the call site.
func (s *Store) DisplayName(path, fallback string) string {
	if e, ok := s.entries[path]; ok && e.Name != "" {
		return e.Name
	}
	return fallback
}

// HasOverride reports whether the user has set any override for path.
func (s *Store) HasOverride(path string) bool {
	e, ok := s.entries[path]
	return ok && e.Name != ""
}

// SetName sets (or clears, if name == "") the display-name override for path
// and persists to disk. Name is whitespace-trimmed; setting it to "" deletes
// the entry entirely so projects.toml stays tidy.
func (s *Store) SetName(path, name string) error {
	if path == "" {
		return errors.New("path is required")
	}
	name = strings.TrimSpace(name)
	e := s.entries[path]
	e.Name = name
	if e == (Entry{}) {
		delete(s.entries, path)
	} else {
		s.entries[path] = e
	}
	return s.Save()
}
