package ws

import (
	"context"
	"strings"
	"sync"
	"time"

	"goflylivechat/internal/assistant"
	"goflylivechat/models"
)

var riskWorkers sync.Map
var riskSlots = make(chan struct{}, 4)

// ScheduleRisk catches up in the background, with a durable per-conversation cursor.
func ScheduleRisk(id string, cfg *assistant.Config) {
	if _, err := models.LoadRisk(id); err != nil {
		return
	}
	if _, loaded := riskWorkers.LoadOrStore(id, struct{}{}); loaded {
		return
	}
	go func() {
		defer riskWorkers.Delete(id)
		select {
		case riskSlots <- struct{}{}:
			defer func() { <-riskSlots }()
		default:
			return
		}
		scanRisk(id, cfg, func() bool { return models.AI() == cfg && cfg.Enabled }, cfg.ClassifyRisk)
	}()
}

func scanRisk(id string, cfg *assistant.Config, active func() bool, classify func([]any) (uint, bool)) {
	for active() {
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" {
			return
		}
		state, err := models.LoadRisk(id)
		if err != nil || state.RetryAt > time.Now().Unix() {
			return
		}
		if state.Failures >= models.MaxRiskAttempts {
			var next models.Message
			if models.DB.Select("id").Where("visitor_id=? AND mes_type='visitor' AND id>?", id, state.FailedThrough).First(&next).Error != nil {
				return
			}
		}
		var messages []models.Message
		if err := models.DB.Where("visitor_id=? AND id>?", id, state.CursorID).Order("id asc").Limit(25).Find(&messages).Error; err != nil || len(messages) == 0 {
			return
		}
		parts, unknown := riskParts(id, messages, cfg.Images)
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" || !active() {
			return
		}
		flags, ok := classify(parts)
		if !ok {
			if active() {
				_ = models.DeferRisk(state)
			}
			return
		}
		if unknown {
			flags |= assistant.RiskUnknown
		}
		if v := models.FindVisitorByVistorId(id); v.ID == 0 || v.AIState().Mode == "human" || !active() {
			return
		}
		advanced, err := models.AdvanceRisk(state, messages[len(messages)-1].ID, flags)
		if err != nil {
			return
		}
		if !advanced {
			continue
		}
		if flags&assistant.RiskHardStop != 0 {
			_ = models.LockManual(id, "对话触发安全风险，已转人工")
			PublishAIState(id)
			return
		}
	}
}

// RunRiskMaintenance retries incomplete scans for conversations that have already been scheduled.
func RunRiskMaintenance(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		cfg := models.AI()
		if cfg != nil && cfg.Enabled && models.DB != nil {
			var ids []string
			models.DB.Table("ai_risk_state AS r").
				Joins("JOIN visitor v ON v.visitor_id=r.visitor_id AND v.deleted_at IS NULL").
				Where("v.ai_mode NOT IN (?) AND (v.ai_mode <> ? OR v.ai_until <= UNIX_TIMESTAMP())", []string{"manual", "handling"}, "human").
				Where("r.retry_at<=? AND EXISTS (SELECT 1 FROM message m WHERE m.visitor_id=r.visitor_id AND m.deleted_at IS NULL AND m.id>r.cursor_id AND (r.failures<? OR (m.id>r.failed_through AND m.mes_type='visitor')))", time.Now().Unix(), models.MaxRiskAttempts).
				Order("r.cursor_id asc").Limit(20).Pluck("r.visitor_id", &ids)
			for _, id := range ids {
				ScheduleRisk(id, cfg)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func riskParts(id string, messages []models.Message, images bool) ([]any, bool) {
	var parts []any
	unknown := false
	size := 0
	for _, m := range messages {
		role := "客户"
		if m.MesType == "kefu" {
			role = "客服"
		}
		if stringsContainAttachment(m.Content) {
			data := ""
			if images {
				data = imageData(id, m.Content, m.ID)
			}
			if data == "" || size+len(data) > 20<<20 {
				unknown = true
				parts = append(parts, map[string]any{"type": "text", "text": role + "：图片或附件未能读取。"})
			} else {
				size += len(data)
				parts = append(parts, map[string]any{"type": "text", "text": role + "发送图片："}, map[string]any{"type": "image_url", "image_url": map[string]string{"url": data}})
			}
		} else {
			text := assistant.Mask(m.Content)
			parts = append(parts, map[string]any{"type": "text", "text": role + "：" + text})
		}
	}
	return parts, unknown
}

func stringsContainAttachment(s string) bool {
	return strings.Contains(s, "img[") || strings.Contains(s, "attachment[")
}
