package tools

import (
	"sync"
	"time"
)

type rateWindow struct {
	times   []int64
	expires int64
}

var LimitQueue = struct {
	sync.Mutex
	LimitQueue map[string]rateWindow
}{LimitQueue: make(map[string]rateWindow)}

// PruneLimits removes idle keys without resetting active limits at midnight.
func PruneLimits(now time.Time) {
	LimitQueue.Lock()
	defer LimitQueue.Unlock()
	for key, window := range LimitQueue.LimitQueue {
		if window.expires < now.Unix() {
			delete(LimitQueue.LimitQueue, key)
		}
	}
}

func LimitFreqSingle(queueName string, count uint, timeWindow int64) bool {
	if count == 0 {
		return false
	}
	LimitQueue.Lock()
	defer LimitQueue.Unlock()
	now := time.Now().Unix()
	window := LimitQueue.LimitQueue[queueName]
	times := window.times
	if uint(len(times)) >= count {
		if now-times[0] <= timeWindow {
			return false
		}
		copy(times, times[1:])
		times = times[:len(times)-1]
	}
	LimitQueue.LimitQueue[queueName] = rateWindow{times: append(times, now), expires: now + timeWindow}
	return true
}
