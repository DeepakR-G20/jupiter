package adapter

import (
	"fmt"
	"sync"
)

// AdapterRegistry holds all registered exchange adapters, keyed by name.
type AdapterRegistry struct {
	mu       sync.RWMutex
	adapters map[string]ExchangeAdapter
}

// NewAdapterRegistry creates a new empty registry.
func NewAdapterRegistry() *AdapterRegistry {
	return &AdapterRegistry{
		adapters: make(map[string]ExchangeAdapter),
	}
}

// Register adds an adapter to the registry. If an adapter with the same name
// already exists it will be overwritten.
func (r *AdapterRegistry) Register(adapter ExchangeAdapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters[adapter.Name()] = adapter
}

// Get returns the adapter registered under the given name, or an error if none
// is found.
func (r *AdapterRegistry) Get(name string) (ExchangeAdapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.adapters[name]
	if !ok {
		return nil, fmt.Errorf("adapter not found: %s", name)
	}
	return a, nil
}

// All returns a slice of every registered adapter in no guaranteed order.
func (r *AdapterRegistry) All() []ExchangeAdapter {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ExchangeAdapter, 0, len(r.adapters))
	for _, a := range r.adapters {
		out = append(out, a)
	}
	return out
}
