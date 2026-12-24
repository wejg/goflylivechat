package tools

import (
	"sync"
	"testing"
	"time"
)

func TestLimitFreqSingleConcurrentWindow(t *testing.T) {
	LimitQueue.Lock()
	clear(LimitQueue.LimitQueue)
	LimitQueue.Unlock()

	var wg sync.WaitGroup
	allowed := make(chan struct{}, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if LimitFreqSingle("test", 1, 60) {
				allowed <- struct{}{}
			}
		}()
	}
	wg.Wait()
	if got := len(allowed); got != 1 {
		t.Fatalf("expected one request in the window, got %d", got)
	}
}

func TestPruneLimitsPreservesActiveWindow(t *testing.T) {
	now := time.Now()
	LimitFreqSingle("expired", 1, 2)
	LimitFreqSingle("active", 1, 120)
	PruneLimits(now.Add(time.Minute))
	if _, ok := LimitQueue.LimitQueue["expired"]; ok {
		t.Fatal("expired limit retained")
	}
	if LimitFreqSingle("active", 1, 120) {
		t.Fatal("active limiter was reset")
	}
}
