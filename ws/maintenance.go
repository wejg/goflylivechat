package ws

import (
	"context"
	"log"
	"runtime"
	"runtime/metrics"
	"time"

	"goflylivechat/common"
	"goflylivechat/models"
	"goflylivechat/tools"
)

// RunMaintenance lives only as long as the HTTP server.
func RunMaintenance(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for tick := 1; ; tick++ {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			for _, user := range ClientList.Snapshot() {
				if now.Sub(user.LastUpdate()).Seconds() >= common.VisitorExpire {
					_ = user.CloseWith("auto_close")
				}
			}
			if tick%2 != 0 {
				continue
			}
			tools.PruneLimits(now)
			SendPingToKefuClient()
			logPerformance()
			reconcilePresence()
			if common.AppChatEnabled() && tick%20 == 0 {
				if n, err := models.PruneExpiredSessions(now); err != nil {
					log.Printf("expired chat session cleanup: %v", err)
				} else if n > 0 {
					log.Printf("expired chat sessions removed=%d", n)
				}
			}
		}
	}
}

func reconcilePresence() {
	var offline []string
	for _, id := range models.FindOnlineVisitorIds() {
		if _, ok := ClientList.Get(id); !ok && id != "" {
			offline = append(offline, id)
		}
	}
	models.UpdateVisitorsOffline(offline)
	// A visitor may have reconnected while the batch UPDATE was running.
	for _, id := range offline {
		mu := presenceLock(id)
		mu.Lock()
		if _, ok := ClientList.Get(id); ok {
			models.UpdateVisitorStatus(id, 1)
		}
		mu.Unlock()
	}
}

func logPerformance() {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	db := models.DB.DB().Stats()
	log.Printf("chat_perf heap_bytes=%d goroutines=%d visitors=%d agents=%d db_in_use=%d db_wait_total=%d ws_overflow_total=%d ws_write_errors_total=%d",
		sample[0].Value.Uint64(), runtime.NumGoroutine(), ClientList.Len(), onlineAgentCount(), db.InUse, db.WaitCount, slowDisconnects.Load(), writeFailures.Load())
}
