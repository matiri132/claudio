package metadata

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/matiri132/claudio/internal/clients"
	"github.com/matiri132/claudio/internal/pathutil"
)

// Entry holds per-project user overrides. Name (cosmetic rename), Groups
// (user-defined supergroup membership), Members (adopted sibling paths)
// and Color are honored today; Notes and Tag are reserved for future verbs.
type Entry struct {
	Name    string   `toml:"name,omitempty"`
	Notes   string   `toml:"notes,omitempty"`
	Tag     string   `toml:"tag,omitempty"`
	Groups  []string `toml:"groups,omitempty"`
	Members []string `toml:"members,omitempty"`
	// Color is the project's own colour ("#7aa2f7"); empty means the
	// colour of its client.
	Color string `toml:"color,omitempty"`
}

func (e Entry) IsEmpty() bool {
	return e.Name == "" && e.Notes == "" && e.Tag == "" &&
		len(e.Groups) == 0 && len(e.Members) == 0 && e.Color == ""
}

// UserGroup is a user-defined supergroup that gathers multiple auto-detected
// projects under a single label in the project table. Cosmetic; no
// filesystem effect.
type UserGroup struct {
	Notes string `toml:"notes,omitempty"`
}

// SessionEntry is per-session metadata keyed by session UUID. Today only
// Starred is honored; Notes is reserved for a future `:note` verb.
type SessionEntry struct {
	Starred bool `toml:"starred,omitempty"`
	// StarredAt is when the session was starred, in Unix nanoseconds: stars
	// keep their number keys in that order. 0 for stars of earlier
	// versions, which come first.
	StarredAt int64  `toml:"starred_at,omitempty"`
	Notes     string `toml:"notes,omitempty"`
}

func (e SessionEntry) IsEmpty() bool {
	return !e.Starred && e.Notes == ""
}

// RoadmapEntry tracks per-backlog-item user state surfaced by the
// `:roadmap` view. Keyed by `roadmap.Item.ID` (a SHA-256 hash of the
// title) so it survives reorderings of BACKLOG.md as long as titles
// don't change. Both fields are omitempty so entries with no
// interaction don't bloat projects.toml.
type RoadmapEntry struct {
	Flagged bool `toml:"flagged,omitempty"`
	Upvotes int  `toml:"upvotes,omitempty"`
}

func (e RoadmapEntry) IsEmpty() bool {
	return !e.Flagged && e.Upvotes == 0
}

// UIPrefs is small UI state that the user expects to survive a restart.
// The file stays a flat namespace under `[ui]` so future toggles can land
// here without schema churn.
type UIPrefs struct {
	// ShowAll lists every session in the tree, not only the open and
	// recent ones.
	ShowAll bool `toml:"show_all,omitempty"`
	// View is the home screen claudio opens on: "" for the session tree,
	// ViewProjects for the project table. Tab switches and saves it.
	View string `toml:"view,omitempty"`
}

// ViewProjects is UIPrefs.View for the project table.
const ViewProjects = "projects"

// Store is the in-memory view of ~/.config/claudio/projects.toml.
type Store struct {
	entries  map[string]Entry
	groups   map[string]UserGroup
	sessions map[string]SessionEntry
	roadmap  map[string]RoadmapEntry
	ui       UIPrefs
	clients  map[string]ClientEntry
}

type fileSchema struct {
	Projects map[string]Entry        `toml:"projects"`
	Groups   map[string]UserGroup    `toml:"groups"`
	Sessions map[string]SessionEntry `toml:"sessions"`
	Roadmap  map[string]RoadmapEntry `toml:"roadmap"`
	UI       UIPrefs                 `toml:"ui"`
	Clients  map[string]ClientEntry  `toml:"clients,omitempty"`
}

// ClientEntry is what the user chose for a client from claudio (:color).
type ClientEntry struct {
	Color string `toml:"color,omitempty"`
}

func Path() string {
	if v := os.Getenv("CLAUDIO_METADATA"); v != "" {
		return v
	}
	return filepath.Join(pathutil.ConfigDir(), "projects.toml")
}

func Load() (*Store, error) {
	s := &Store{
		entries:  map[string]Entry{},
		groups:   map[string]UserGroup{},
		sessions: map[string]SessionEntry{},
		roadmap:  map[string]RoadmapEntry{},
		clients:  map[string]ClientEntry{},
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
	if fs.Sessions != nil {
		s.sessions = fs.Sessions
	}
	if fs.Roadmap != nil {
		s.roadmap = fs.Roadmap
	}
	s.ui = fs.UI
	if fs.Clients != nil {
		s.clients = fs.Clients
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
	if err := enc.Encode(fileSchema{Projects: s.entries, Groups: s.groups, Sessions: s.sessions, Roadmap: s.roadmap, UI: s.ui, Clients: s.clients}); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// ----- client colours -----

// ClientColor returns the colour chosen for a client with :color, or "".
func (s *Store) ClientColor(name string) string {
	if s == nil {
		return ""
	}
	return s.clients[name].Color
}

// ClientColors returns every colour chosen with :color.
func (s *Store) ClientColors() map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	for k, v := range s.clients {
		if v.Color != "" {
			out[k] = v.Color
		}
	}
	return out
}

// ColorChoices returns the client and project colours set from claudio.
func (s *Store) ColorChoices() clients.Chosen {
	return clients.Chosen{Clients: s.ClientColors(), Projects: s.ProjectColors()}
}

// ProjectColors returns every project colour set with :color, by path.
func (s *Store) ProjectColors() map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	for path, e := range s.entries {
		if e.Color != "" {
			out[path] = e.Color
		}
	}
	return out
}

// SetProjectColor stores a project's own colour; "" goes back to the
// colour of its client.
func (s *Store) SetProjectColor(path, color string) error {
	e := s.entries[path]
	e.Color = color
	if e.IsEmpty() {
		delete(s.entries, path)
	} else {
		s.entries[path] = e
	}
	return s.Save()
}

// SetClientColor stores a client's colour; "" goes back to the default.
func (s *Store) SetClientColor(name, color string) error {
	if color == "" {
		delete(s.clients, name)
	} else {
		s.clients[name] = ClientEntry{Color: color}
	}
	return s.Save()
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

// MemberOwners maps each adopted member path to the project path that
// declares it via `members`. Auto-detected grouping keys off directory
// ancestry, so sibling projects can never share a row; declaring a member
// attaches its sessions to the owning project regardless of where it sits
// on disk.
//
// Self-references are ignored. When two projects claim the same member the
// lexicographically first owner wins, so the mapping stays stable across
// runs no matter how Go orders the map.
func (s *Store) MemberOwners() map[string]string {
	if len(s.entries) == 0 {
		return nil
	}
	owners := make([]string, 0, len(s.entries))
	for path := range s.entries {
		if len(s.entries[path].Members) > 0 {
			owners = append(owners, path)
		}
	}
	if len(owners) == 0 {
		return nil
	}
	sort.Strings(owners)

	out := make(map[string]string)
	for _, owner := range owners {
		for _, m := range s.entries[owner].Members {
			if m == "" || m == owner {
				continue
			}
			if _, taken := out[m]; taken {
				continue
			}
			out[m] = owner
		}
	}
	return out
}

// ----- session stars -----

// IsStarred reports whether the session UUID has been marked starred.
func (s *Store) IsStarred(sessionID string) bool {
	if s.sessions == nil {
		return false
	}
	return s.sessions[sessionID].Starred
}

// ToggleStar flips the starred bit for sessionID and persists. If the
// resulting SessionEntry has no other content, the entire row is dropped
// from projects.toml to keep the file tidy.
func (s *Store) ToggleStar(sessionID string) error {
	if sessionID == "" {
		return errors.New("session id is required")
	}
	if s.sessions == nil {
		s.sessions = map[string]SessionEntry{}
	}
	e := s.sessions[sessionID]
	e.Starred = !e.Starred
	e.StarredAt = 0
	if e.Starred {
		e.StarredAt = time.Now().UnixNano()
	}
	if e.IsEmpty() {
		delete(s.sessions, sessionID)
	} else {
		s.sessions[sessionID] = e
	}
	return s.Save()
}

// ----- roadmap (BACKLOG.md interactions) -----

// Roadmap returns the per-item user state for the given hash, or the
// zero value when the item has never been flagged or upvoted.
func (s *Store) Roadmap(id string) RoadmapEntry {
	if s.roadmap == nil {
		return RoadmapEntry{}
	}
	return s.roadmap[id]
}

// ToggleRoadmapFlag flips the Flagged bit on the roadmap entry,
// persisting the change. Empty entries (no flag + 0 upvotes) are
// pruned from the map so projects.toml stays tidy.
func (s *Store) ToggleRoadmapFlag(id string) error {
	if id == "" {
		return errors.New("item id is required")
	}
	if s.roadmap == nil {
		s.roadmap = map[string]RoadmapEntry{}
	}
	e := s.roadmap[id]
	e.Flagged = !e.Flagged
	if e.IsEmpty() {
		delete(s.roadmap, id)
	} else {
		s.roadmap[id] = e
	}
	return s.Save()
}

// AdjustRoadmapUpvotes adds delta to the upvote counter and persists.
// Clamps at 0 (no negative votes) — downvote on a 0-vote item is a
// no-op rather than a refusal so the keybind feels frictionless.
func (s *Store) AdjustRoadmapUpvotes(id string, delta int) error {
	if id == "" {
		return errors.New("item id is required")
	}
	if s.roadmap == nil {
		s.roadmap = map[string]RoadmapEntry{}
	}
	e := s.roadmap[id]
	e.Upvotes += delta
	if e.Upvotes < 0 {
		e.Upvotes = 0
	}
	if e.IsEmpty() {
		delete(s.roadmap, id)
	} else {
		s.roadmap[id] = e
	}
	return s.Save()
}

// ----- UI prefs -----

// ShowAll reports whether the tree lists every session (`:activity`).
func (s *Store) ShowAll() bool {
	return s.ui.ShowAll
}

// ToggleShowAll flips ShowAll and persists.
func (s *Store) ToggleShowAll() (all bool, err error) {
	s.ui.ShowAll = !s.ui.ShowAll
	return s.ui.ShowAll, s.Save()
}

// View is the home screen to open on: "" or ViewProjects.
func (s *Store) View() string {
	return s.ui.View
}

// SetView stores the home screen to open on and persists it.
func (s *Store) SetView(view string) error {
	if s.ui.View == view {
		return nil
	}
	s.ui.View = view
	return s.Save()
}

// StarredIDs returns the UUIDs of all starred sessions in the order they
// were starred; stars of earlier versions, without a time, come first in
// alphabetic order.
func (s *Store) StarredIDs() []string {
	if s.sessions == nil {
		return nil
	}
	out := make([]string, 0, len(s.sessions))
	for id, e := range s.sessions {
		if e.Starred {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := s.sessions[out[i]].StarredAt, s.sessions[out[j]].StarredAt
		if a != b {
			return a < b
		}
		return out[i] < out[j]
	})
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
