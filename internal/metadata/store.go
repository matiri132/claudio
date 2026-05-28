package metadata

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Entry holds per-project user overrides. Only Name (cosmetic rename) and
// Groups (user-defined supergroup membership) are honored today; Notes and
// Tag are reserved for future verbs.
type Entry struct {
	Name   string   `toml:"name,omitempty"`
	Notes  string   `toml:"notes,omitempty"`
	Tag    string   `toml:"tag,omitempty"`
	Groups []string `toml:"groups,omitempty"`
}

func (e Entry) IsEmpty() bool {
	return e.Name == "" && e.Notes == "" && e.Tag == "" && len(e.Groups) == 0
}

// UserGroup is a user-defined supergroup that gathers multiple auto-detected
// projects under a single label in the TUI. Cosmetic; no filesystem effect.
type UserGroup struct {
	Notes string `toml:"notes,omitempty"`
}

// Store is the in-memory view of ~/.config/claudio/projects.toml.
type Store struct {
	entries map[string]Entry
	groups  map[string]UserGroup
}

type fileSchema struct {
	Projects map[string]Entry     `toml:"projects"`
	Groups   map[string]UserGroup `toml:"groups"`
}

func Path() string {
	if v := os.Getenv("CLAUDIO_METADATA"); v != "" {
		return v
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "claudio", "projects.toml")
}

func Load() (*Store, error) {
	s := &Store{
		entries: map[string]Entry{},
		groups:  map[string]UserGroup{},
	}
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
	if fs.Groups != nil {
		s.groups = fs.Groups
	}
	return s, nil
}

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
	if err := enc.Encode(fileSchema{Projects: s.entries, Groups: s.groups}); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// ----- display-name overrides -----

func (s *Store) DisplayName(path, fallback string) string {
	if e, ok := s.entries[path]; ok && e.Name != "" {
		return e.Name
	}
	return fallback
}

func (s *Store) HasOverride(path string) bool {
	e, ok := s.entries[path]
	return ok && e.Name != ""
}

func (s *Store) SetName(path, name string) error {
	if path == "" {
		return errors.New("path is required")
	}
	name = strings.TrimSpace(name)
	e := s.entries[path]
	e.Name = name
	if e.IsEmpty() {
		delete(s.entries, path)
	} else {
		if s.entries == nil {
			s.entries = map[string]Entry{}
		}
		s.entries[path] = e
	}
	return s.Save()
}

// ----- user groups -----

func (s *Store) HasGroup(name string) bool {
	if s.groups == nil {
		return false
	}
	_, ok := s.groups[name]
	return ok
}

// GroupNames returns user-group names sorted alphabetically. Used by the
// `:group` Tab-completion handler.
func (s *Store) GroupNames() []string {
	names := make([]string, 0, len(s.groups))
	for name := range s.groups {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// CreateGroup adds a new empty user-group. Errors if the name already exists.
func (s *Store) CreateGroup(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("group name is required")
	}
	if s.groups == nil {
		s.groups = map[string]UserGroup{}
	}
	if _, ok := s.groups[name]; ok {
		return fmt.Errorf("group %q already exists", name)
	}
	s.groups[name] = UserGroup{}
	return s.Save()
}

// DeleteGroup removes the named user-group and strips it from every project's
// Groups slice. Use sparingly — there's no recovery via :trash for this.
func (s *Store) DeleteGroup(name string) error {
	if _, ok := s.groups[name]; !ok {
		return fmt.Errorf("group %q does not exist", name)
	}
	delete(s.groups, name)
	for path, e := range s.entries {
		if len(e.Groups) == 0 {
			continue
		}
		filtered := e.Groups[:0]
		for _, g := range e.Groups {
			if g != name {
				filtered = append(filtered, g)
			}
		}
		e.Groups = filtered
		if e.IsEmpty() {
			delete(s.entries, path)
		} else {
			s.entries[path] = e
		}
	}
	return s.Save()
}

// AddToGroup adds the project at path to the named user-group. The group
// must already exist (created via CreateGroup). No-op if already a member.
func (s *Store) AddToGroup(path, group string) error {
	if path == "" {
		return errors.New("project path is required")
	}
	if !s.HasGroup(group) {
		return fmt.Errorf("group %q does not exist; create it with `:group create %s`", group, group)
	}
	e := s.entries[path]
	for _, g := range e.Groups {
		if g == group {
			return nil
		}
	}
	e.Groups = append(e.Groups, group)
	sort.Strings(e.Groups)
	if s.entries == nil {
		s.entries = map[string]Entry{}
	}
	s.entries[path] = e
	return s.Save()
}

// RemoveFromGroup is the inverse of AddToGroup. No-op if the project wasn't
// a member.
func (s *Store) RemoveFromGroup(path, group string) error {
	e, ok := s.entries[path]
	if !ok {
		return nil
	}
	found := false
	filtered := e.Groups[:0]
	for _, g := range e.Groups {
		if g == group {
			found = true
			continue
		}
		filtered = append(filtered, g)
	}
	if !found {
		return nil
	}
	e.Groups = filtered
	if e.IsEmpty() {
		delete(s.entries, path)
	} else {
		s.entries[path] = e
	}
	return s.Save()
}

// ProjectGroups returns the user-groups that contain the given project path.
func (s *Store) ProjectGroups(path string) []string {
	e, ok := s.entries[path]
	if !ok {
		return nil
	}
	out := append([]string(nil), e.Groups...)
	sort.Strings(out)
	return out
}

// ProjectsInGroup returns project paths that belong to the named user-group.
func (s *Store) ProjectsInGroup(group string) []string {
	var out []string
	for path, e := range s.entries {
		for _, g := range e.Groups {
			if g == group {
				out = append(out, path)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}
