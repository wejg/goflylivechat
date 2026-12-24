package registry

import "sync"

// Registry stores live connections without exposing a map to concurrent callers.
type Registry[T comparable] struct {
	mu    sync.RWMutex
	items map[string]T
}

func New[T comparable]() *Registry[T] {
	return &Registry[T]{items: make(map[string]T)}
}

// Set atomically replaces a connection and returns the displaced value.
func (r *Registry[T]) Set(key string, value T) T {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.items[key]
	r.items[key] = value
	return old
}

func (r *Registry[T]) Get(key string) (T, bool) {
	r.mu.RLock()
	value, ok := r.items[key]
	r.mu.RUnlock()
	return value, ok
}

func (r *Registry[T]) Delete(key string) {
	r.mu.Lock()
	delete(r.items, key)
	r.mu.Unlock()
}

// DeleteIf prevents delayed cleanup from removing a replacement connection.
func (r *Registry[T]) DeleteIf(key string, expected T) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if current, ok := r.items[key]; !ok || current != expected {
		return false
	}
	delete(r.items, key)
	return true
}

func (r *Registry[T]) Snapshot() []T {
	r.mu.RLock()
	values := make([]T, 0, len(r.items))
	for _, value := range r.items {
		values = append(values, value)
	}
	r.mu.RUnlock()
	return values
}

func (r *Registry[T]) Len() int {
	r.mu.RLock()
	length := len(r.items)
	r.mu.RUnlock()
	return length
}
