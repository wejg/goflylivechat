package models

import (
	"errors"
	"time"

	"github.com/jinzhu/gorm"
	"goflylivechat/internal/assistant"
)

// CursorID tracks processing progress. RiskUnknown records holes in that history.
type RiskState struct {
	Failures      uint
	RetryAt       int64
	FailedThrough uint
	VisitorID     string `gorm:"column:visitor_id;primary_key"`
	CursorID      uint   `gorm:"column:cursor_id"`
	Flags         uint   `gorm:"column:flags"`
}

func (RiskState) TableName() string { return "ai_risk_state" }

func LoadRisk(id string) (RiskState, error) {
	state := RiskState{VisitorID: id}
	if DB == nil {
		return state, errors.New("database unavailable")
	}
	if err := DB.Exec("INSERT IGNORE INTO ai_risk_state (visitor_id,cursor_id,flags) VALUES (?,0,0)", id).Error; err != nil {
		return state, err
	}
	err := DB.Where("visitor_id=?", id).First(&state).Error
	return state, err
}

// PeekRisk reports missing or unavailable state as incomplete without changing it.
func PeekRisk(id string, through uint) (uint, bool) {
	if DB == nil {
		return 0, false
	}
	var state RiskState
	if err := DB.Where("visitor_id=?", id).First(&state).Error; err != nil {
		return 0, false
	}
	return state.Flags, state.CursorID >= through && state.Flags&assistant.RiskUnknown == 0
}

const MaxRiskAttempts = 5

// After the last retry, only a new visitor message can restart this batch.
func DeferRisk(state RiskState) error {
	var last uint
	if err := DB.Model(&Message{}).Where("visitor_id=? AND mes_type='visitor'", state.VisitorID).Select("COALESCE(MAX(id),0)").Row().Scan(&last); err != nil {
		return err
	}
	n := min(state.Failures+1, uint(MaxRiskAttempts))
	delay := time.Minute << (n - 1)
	return DB.Model(&RiskState{}).Where("visitor_id=? AND cursor_id=? AND failures=?", state.VisitorID, state.CursorID, state.Failures).
		UpdateColumns(map[string]any{"failures": n, "retry_at": time.Now().Add(delay).Unix(), "failed_through": last}).Error
}

// AdvanceRisk commits flags and cursor together. A concurrent scan cannot erase newer results.
func AdvanceRisk(state RiskState, through uint, flags uint) (bool, error) {
	if through <= state.CursorID {
		return false, errors.New("invalid cursor")
	}
	result := DB.Model(&RiskState{}).Where("visitor_id=? AND cursor_id=?", state.VisitorID, state.CursorID).
		UpdateColumns(map[string]any{"cursor_id": through, "flags": gorm.Expr("flags | ?", flags), "failures": 0, "retry_at": 0, "failed_through": 0})
	return result.RowsAffected == 1, result.Error
}
