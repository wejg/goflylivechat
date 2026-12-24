package tools

import (
	"sync"
	"testing"
)

func TestMyTest(t *testing.T) {
	MyTest()
}
func TestMyStruct(t *testing.T) {
	MyStruct()
}

type SMap struct {
	sync.RWMutex
	Map map[int]int
}

func (l *SMap) readMap(key int) (int, bool) {
	l.RLock()
	value, ok := l.Map[key]
	l.RUnlock()
	return value, ok
}

func (l *SMap) writeMap(key int, value int) {
	l.Lock()
	l.Map[key] = value
	l.Unlock()
}

func TestMyMap(t *testing.T) {
	const count = 10000
	m := &SMap{Map: make(map[int]int)}
	var wg sync.WaitGroup
	wg.Add(2 * count)
	for i := 0; i < count; i++ {
		go func(key int) {
			defer wg.Done()
			m.writeMap(key, key)
		}(i)
		go func(key int) {
			defer wg.Done()
			m.readMap(key)
		}(i)
	}
	wg.Wait()
	for i := 0; i < count; i++ {
		if value, ok := m.readMap(i); !ok || value != i {
			t.Fatalf("key %d: got %d, found=%t", i, value, ok)
		}
	}
}
