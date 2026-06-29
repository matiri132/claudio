package backend

import "sort"

// Registry holds the set of backends claudio knows about. main.go
// builds the registry at startup and hands it to the TUI. The TUI
// queries it for available backends instead of importing concrete
// packages directly.
type Registry struct {
	backends map[string]Backend
}

// NewRegistry returns an empty registry. Callers add backends via
// Register().
func NewRegistry() *Registry {
	return &Registry{backends: map[string]Backend{}}
}

// Register adds a backend to the registry. Last-write-wins on
// duplicate names; callers shouldn't register the same name twice
// (treated as a programming error rather than a runtime condition).
func (r *Registry) Register(b Backend) {
	r.backends[b.Name()] = b
}

// All returns every registered backend, sorted by Name for stable
// iteration order across runs.
func (r *Registry) All() []Backend {
	out := make([]Backend, 0, len(r.backends))
	for _, b := range r.backends {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Enabled returns only the backends whose Detect() reports installed.
// The TUI uses this to skip the discovery loop for backends the user
// doesn't have on the host.
func (r *Registry) Enabled() []Backend {
	var out []Backend
	for _, b := range r.All() {
		if b.Detect().Installed {
			out = append(out, b)
		}
	}
	return out
}

// ByName returns the backend with the given name or nil if not
// registered.
func (r *Registry) ByName(name string) Backend {
	return r.backends[name]
}
