package registry

import (
	"sync"
	"testing"
)

func TestRegistryConcurrentAccess(t *testing.T) {
	r := New[int]()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r.Set("user", i)
			_, _ = r.Get("user")
			_ = r.Snapshot()
		}(i)
	}
	wg.Wait()

	if r.Len() != 1 {
		t.Fatalf("expected one user, got %d", r.Len())
	}
	if _, ok := r.Get("user"); !ok {
		t.Fatal("expected user to be present")
	}
	r.Delete("user")
	if r.Len() != 0 {
		t.Fatalf("expected empty registry, got %d", r.Len())
	}
}

func TestDelayedDisconnectKeepsReplacement(t *testing.T) {
	r := New[*int]()
	first, next := new(int), new(int)
	r.Set("agent", first)
	if r.Set("agent", next) != first || r.DeleteIf("agent", first) {
		t.Fatal("stale connection removed its replacement")
	}
	if !r.DeleteIf("agent", next) || r.Len() != 0 {
		t.Fatal("current connection not removed")
	}
}
