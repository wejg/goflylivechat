package ws

import (
	"context"
	"strings"
	"sync"
	"time"

	"goflylivechat/internal/assistant"
	"goflylivechat/models"
)

var summaryWorkers sync.Map
var summarySlots = make(chan struct{}, 2)

func ScheduleSummary(id string, cfg *assistant.Config) {
	if models.DB == nil || models.DB.Exec("INSERT IGNORE INTO ai_support_summary(visitor_id,cursor_id,summary,retry_at) VALUES (?,0,'',0)", id).Error != nil {
		return
	}
	if _, ok := summaryWorkers.LoadOrStore(id, struct{}{}); ok {
		return
	}
	go func() {
		defer summaryWorkers.Delete(id)
		select {
		case summarySlots <- struct{}{}:
			defer func() { <-summarySlots }()
		default:
			return
		}
		scanSummary(id, func() bool { return models.AI() == cfg && cfg.Enabled }, func(prev string, parts []string) (string, bool) {
			next, ok := cfg.Summarize(prev, parts)
			if !ok {
				return "", false
			}
			if next != "" && !cfg.ReviewSummary(next) {
				return "", false
			}
			return next, true
		})
	}()
}

func scanSummary(id string, active func() bool, summarize func(string, []string) (string, bool)) {
	for active() {
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" {
			return
		}
		var state models.SupportSummary
		if models.DB.Where("visitor_id=?", id).First(&state).Error != nil || state.RetryAt > time.Now().Unix() {
			return
		}
		if state.Failures >= 5 {
			var next models.Message
			if models.DB.Select("id").Where("visitor_id=? AND mes_type='visitor' AND id>?", id, state.FailedThrough).First(&next).Error != nil {
				return
			}
		}
		var messages []models.Message
		if models.DB.Where("visitor_id=? AND id>?", id, state.CursorID).Order("id asc").Limit(25).Find(&messages).Error != nil || len(messages) == 0 {
			return
		}
		parts := make([]string, 0, len(messages))
		for _, m := range messages {
			role := "客户"
			if m.MesType == "kefu" {
				role = "客服"
			}
			if !stringsContainAttachment(m.Content) && assistant.IsOutOfScope(m.Content) {
				continue
			}
			text := assistant.Mask(m.Content)
			if stringsContainAttachment(m.Content) {
				text = "[附件内容未读取]"
			}
			parts = append(parts, role+"："+text)
		}
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" || !active() {
			return
		}
		if len(parts) == 0 {
			result := models.DB.Model(&models.SupportSummary{}).Where("visitor_id=? AND cursor_id=?", id, state.CursorID).UpdateColumns(map[string]any{"cursor_id": messages[len(messages)-1].ID, "retry_at": 0, "failures": 0, "failed_through": 0})
			if result.Error != nil {
				return
			}
			continue
		}
		summary, ok := summarize(state.Summary, parts)
		if ok && summary != "" && assistant.IsOutOfScope(summary) {
			ok = false
		}
		if !ok {
			var last uint
			if models.DB.Model(&models.Message{}).Where("visitor_id=? AND mes_type='visitor'", id).Select("COALESCE(MAX(id),0)").Row().Scan(&last) != nil {
				return
			}
			n := min(state.Failures+1, uint(5))
			models.DB.Model(&models.SupportSummary{}).Where("visitor_id=? AND cursor_id=? AND failures=?", id, state.CursorID, state.Failures).UpdateColumns(map[string]any{"retry_at": time.Now().Add(time.Minute << (n - 1)).Unix(), "failures": n, "failed_through": last})
			return
		}
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" || !active() {
			return
		}
		result := models.DB.Model(&models.SupportSummary{}).Where("visitor_id=? AND cursor_id=?", id, state.CursorID).UpdateColumns(map[string]any{"cursor_id": messages[len(messages)-1].ID, "summary": assistant.Mask(strings.TrimSpace(summary)), "retry_at": 0, "failures": 0, "failed_through": 0})
		if result.Error != nil {
			return
		}
	}
}

func RunSummaryMaintenance(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		cfg := models.AI()
		if cfg != nil && cfg.Enabled && models.DB != nil {
			var ids []string
			models.DB.Table("ai_support_summary AS s").Joins("JOIN visitor v ON v.visitor_id=s.visitor_id AND v.deleted_at IS NULL").Where("v.ai_mode NOT IN (?) AND (v.ai_mode <> ? OR v.ai_until <= UNIX_TIMESTAMP())", []string{"manual", "handling"}, "human").Where("s.retry_at<=? AND EXISTS (SELECT 1 FROM message m WHERE m.visitor_id=s.visitor_id AND m.deleted_at IS NULL AND m.id>s.cursor_id AND (s.failures<5 OR (m.id>s.failed_through AND m.mes_type='visitor')))", time.Now().Unix()).Order("s.cursor_id asc").Limit(20).Pluck("s.visitor_id", &ids)
			for _, id := range ids {
				ScheduleSummary(id, cfg)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
