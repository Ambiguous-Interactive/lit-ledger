package connector

import (
	"fmt"
	"sort"
	"sync"

	"github.com/Ambiguous-Interactive/lit-ledger/internal/sources"
)

// Registry is the process-scoped index of installed Connector
// implementations. Registrations are validated against the canonical
// sources registry in internal/sources so a connector cannot shadow or
// impersonate a source ID the rest of the system does not know about.
//
// Concurrency: Register and List/Get are safe for concurrent use. In
// practice Register is only called during wiring (cmd/server/main.go) and
// Get/List are the hot paths.
type Registry struct {
	mu         sync.RWMutex
	connectors map[string]Connector
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{connectors: map[string]Connector{}}
}

// Default is a package-level Registry useful for simple wirings. Tests
// construct their own Registry via NewRegistry so the default is not
// polluted across test runs; production wiring is free to use either.
var Default = NewRegistry()

// Register adds c to the registry. It returns an error if c.SourceID() is
// not present in internal/sources.Registry, or if a connector for the
// same source has already been registered.
func (r *Registry) Register(c Connector) error {
	if r == nil {
		return fmt.Errorf("connector registry is nil")
	}
	if c == nil {
		return fmt.Errorf("cannot register nil connector")
	}
	id := c.SourceID()
	if id == "" {
		return fmt.Errorf("connector has empty SourceID")
	}
	if !sources.Valid(id) {
		return fmt.Errorf("connector source id %q is not in sources.Registry", id)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.connectors[id]; dup {
		return fmt.Errorf("connector for %q already registered", id)
	}
	r.connectors[id] = c
	return nil
}

// Get returns the connector registered for id, or (nil, false) if none is
// registered.
func (r *Registry) Get(id string) (Connector, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.connectors[id]
	return c, ok
}

// List returns every registered connector sorted by SourceID for
// deterministic test + UI ordering.
func (r *Registry) List() []Connector {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Connector, 0, len(r.connectors))
	for _, c := range r.connectors {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SourceID() < out[j].SourceID()
	})
	return out
}

// Len returns the number of registered connectors.
func (r *Registry) Len() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.connectors)
}
