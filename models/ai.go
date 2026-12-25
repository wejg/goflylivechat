package models

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jinzhu/gorm"
	"goflylivechat/common"
	"goflylivechat/internal/assistant"
)

type AISetting struct {
	ID              uint
	Enabled, Images bool
	Base, Model     string
	Secret          []byte
	Knowledge       string
}

func (AISetting) TableName() string { return "ai_setting" }

var activeAI atomic.Pointer[assistant.Config]

func AI() *assistant.Config { return activeAI.Load() }

func AIEnabled() bool { c := AI(); return c != nil && c.Enabled }

func keyCipher() (cipher.AEAD, error) {
	secret := os.Getenv("GOFLY_JWT_SECRET")
	if !common.ValidJWTSecret() {
		return nil, errors.New("请先配置至少 32 字节的随机 GOFLY_JWT_SECRET")
	}
	key := sha256.Sum256([]byte("gofly/ai-key/v1:" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func loadKnowledge(cfg *assistant.Config, md string) error {
	entries, err := assistant.Parse(md)
	if err != nil {
		return err
	}
	cfg.Entries = entries
	cfg.Count = len(entries)
	cfg.KnowledgeTitle = "客服知识库"
	first, _, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(md, "\uFEFF")), "\n")
	if title, ok := strings.CutPrefix(first, "# "); ok && strings.TrimSpace(title) != "" && len([]rune(title)) <= 120 {
		cfg.KnowledgeTitle = strings.TrimSpace(title)
	}
	return nil
}

func LoadAI() error {
	var row AISetting
	err := DB.First(&row, 1).Error
	if gorm.IsRecordNotFoundError(err) {
		activeAI.Store(nil)
		return nil
	}
	if err != nil {
		return err
	}
	cfg := &assistant.Config{Base: row.Base, Model: row.Model, Enabled: row.Enabled, Images: row.Images}
	if row.Knowledge != "" {
		if err := loadKnowledge(cfg, row.Knowledge); err != nil {
			return err
		}
	}
	if len(row.Secret) > 0 {
		a, e := keyCipher()
		if e == nil && len(row.Secret) > a.NonceSize() {
			plain, e := a.Open(nil, row.Secret[:a.NonceSize()], row.Secret[a.NonceSize():], nil)
			if e == nil {
				cfg.Key = string(plain)
			}
		}
	}
	if cfg.Key == "" && (len(row.Secret) > 0 || row.Enabled) {
		cfg.KeyError = true
		cfg.Enabled = false
	}
	activeAI.Store(cfg)
	return nil
}

func SaveAI(cfg assistant.Config, md string) error {
	old := AI()
	row := AISetting{ID: 1, Enabled: cfg.Enabled, Images: cfg.Images, Base: cfg.Base, Model: cfg.Model}
	if old != nil {
		if err := DB.First(&row, 1).Error; err != nil {
			return errors.New("读取配置失败")
		}
		row.Enabled, row.Images, row.Base, row.Model = cfg.Enabled, cfg.Images, cfg.Base, cfg.Model
		if old.KeyError && cfg.Key == "" {
			return errors.New("已保存的密钥不可用，请恢复原服务密钥或重新填写 API Key 后保存")
		}
		if cfg.Key == "" && cfg.Base == old.Base {
			cfg.Key = old.Key
		}
		cfg.Entries, cfg.Count, cfg.KnowledgeTitle = old.Entries, old.Count, old.KnowledgeTitle
	}
	if md != "" {
		if err := loadKnowledge(&cfg, md); err != nil {
			return err
		}
		row.Knowledge = md
	}
	if cfg.Enabled && (cfg.Count == 0 || cfg.Model == "" || cfg.Key == "" || cfg.Base == "") {
		return errors.New("启用前请填写接口地址、密钥、模型并上传有效知识库")
	}
	if cfg.Base != "" && !assistant.ValidBase(cfg.Base) {
		return errors.New("请填写 HTTPS 接口根地址（含版本路径）")
	}
	row.Secret = nil
	if cfg.Key != "" {
		a, err := keyCipher()
		if err != nil {
			return err
		}
		nonce := make([]byte, a.NonceSize())
		if _, err = rand.Read(nonce); err != nil {
			return err
		}
		row.Secret = a.Seal(nonce, nonce, []byte(cfg.Key), nil)
	}
	if cfg.Enabled && cfg.Images && !common.AppChatEnabled() {
		if err := EnsureUploadSchema(); err != nil {
			return errors.New("无法初始化图片归属记录")
		}
	}
	if err := DB.Save(&row).Error; err != nil {
		return errors.New("保存 AI 配置失败")
	}
	activeAI.Store(&cfg)
	return nil
}

type AIState struct {
	Mode   string `json:"mode"`
	Reason string `json:"reason"`
}

func (v Visitor) AIState() AIState {
	switch v.AIMode {
	case "manual", "handling":
		return AIState{Mode: "human", Reason: v.AIReason}
	case "human":
		// Older builds stored timed pauses under "human".
		if v.AIUntil > time.Now().Unix() {
			return AIState{Mode: "human", Reason: v.AIReason}
		}
	case "waiting", "locked", "notice":
		return AIState{Mode: "notice", Reason: v.AIReason}
	}
	return AIState{}
}

func (v Visitor) CanReply(mid uint) bool {
	return v.ID != 0 && v.AIState().Mode != "human" && mid > v.AIAfterID
}

func aiStateColumns(mode, reason string) map[string]any {
	return map[string]any{"ai_mode": mode, "ai_reason": reason, "ai_until": 0}
}

func SetManual(id string, on bool) error {
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	var v Visitor
	if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("visitor_id=?", id).First(&v).Error; err != nil {
		return err
	}
	if on {
		if err := tx.Model(&v).UpdateColumns(aiStateColumns("manual", "")).Error; err != nil {
			return err
		}
	} else if v.AIState().Mode == "human" {
		// Invalidate in-flight replies even if an agent toggles twice without sending a message.
		var last uint
		if err := tx.Model(&Message{}).Where("visitor_id=?", id).Select("COALESCE(MAX(id),0)").Row().Scan(&last); err != nil {
			return err
		}
		if err := tx.Model(&v).UpdateColumns(map[string]any{"ai_mode": "", "ai_reason": "", "ai_until": 0, "ai_after_id": last}).Error; err != nil {
			return err
		}
		// Clear historical hard-stop risk bits up to the resumed cursor so an agent-approved resume works cleanly.
		keepMask := ^uint32(assistant.RiskHardStop)
		_ = tx.Model(&RiskState{}).Where("visitor_id=?", id).UpdateColumns(map[string]any{
			"flags":          gorm.Expr("flags & ?", keepMask),
			"cursor_id":      gorm.Expr("GREATEST(cursor_id, ?)", last),
			"failures":       0,
			"retry_at":       0,
			"failed_through": 0,
		}).Error
	}
	return tx.Commit().Error
}

// LockManual immediately locks a visitor conversation into manual mode due to a safety trigger.
func LockManual(id, reason string) error {
	if DB == nil {
		return errors.New("database unavailable")
	}
	if reason == "" {
		reason = "触发安全拦截，已转人工"
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer tx.Rollback()
	var v Visitor
	if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("visitor_id=?", id).First(&v).Error; err != nil {
		return err
	}
	if v.AIState().Mode == "human" && v.AIReason == "" {
		return tx.Commit().Error
	}
	if err := tx.Model(&v).UpdateColumns(aiStateColumns("manual", reason)).Error; err != nil {
		return err
	}
	return tx.Commit().Error
}

func AIHistory(id string, mid uint) ([]Message, bool) {
	var list []Message
	err := DB.Where("visitor_id=?", id).Order("id desc").Limit(50).Find(&list).Error
	return list, err == nil && len(list) > 0 && list[0].ID == mid && list[0].MesType == "visitor"
}

// Both manual replies and AI decisions serialize on the visitor row.
func FinishAI(v Visitor, mid uint, cfg *assistant.Config, d assistant.Decision, reason string) (uint, error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return 0, tx.Error
	}
	defer tx.Rollback()
	var current Visitor
	if err := tx.Set("gorm:query_option", "FOR UPDATE").Where("visitor_id=?", v.VisitorId).First(&current).Error; err != nil {
		return 0, err
	}
	if !current.CanReply(mid) || current.ToId != v.ToId || !AIEnabled() {
		return 0, nil
	}
	var last Message
	if err := tx.Where("visitor_id=?", v.VisitorId).Order("id desc").First(&last).Error; err != nil {
		return 0, err
	}
	if last.ID != mid || last.MesType != "visitor" {
		return 0, nil
	}
	if AI() != cfg {
		reason = "接待配置已更新，请人工确认"
		d.Reply = ""
	}
	var state map[string]any
	if d.Lock {
		lockReason := reason
		if lockReason == "" {
			lockReason = "触发安全拦截，已转人工"
		}
		state = aiStateColumns("manual", lockReason)
		if d.Reply == "" {
			if err := tx.Model(&current).UpdateColumns(state).Error; err != nil {
				return 0, err
			}
			return 0, tx.Commit().Error
		}
	} else if reason != "" {
		state = aiStateColumns("notice", reason)
		if d.Reply == "" {
			if err := tx.Model(&current).UpdateColumns(state).Error; err != nil {
				return 0, err
			}
			return 0, tx.Commit().Error
		}
	} else if current.AIMode != "" {
		state = aiStateColumns("", "")
	}
	if d.Reply == "" {
		return 0, nil
	}
	msg := Message{VisitorId: v.VisitorId, KefuId: v.ToId, Content: d.Reply, MesType: "kefu", Status: "unread", AutoReplyType: "ai"}
	if err := tx.Create(&msg).Error; err != nil {
		return 0, err
	}
	if err := queueAppPush(tx, &msg); err != nil {
		return 0, err
	}
	if err := updatePreview(tx, current.ID, msg.Content, state); err != nil {
		return 0, err
	}
	return msg.ID, tx.Commit().Error
}
