package models

import (
	"errors"
	"github.com/jinzhu/gorm"
)

// RiskState stores only categorical flags and the last fully scanned message ID.
type RiskState struct {
	VisitorID string `gorm:"column:visitor_id;primary_key"`
	CursorID  uint   `gorm:"column:cursor_id"`
	Flags     uint   `gorm:"column:flags"`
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
	return state.Flags, state.CursorID >= through
}

// AdvanceRisk commits flags and cursor together. A concurrent scan cannot erase newer results.
func AdvanceRisk(state RiskState, through uint, flags uint) (bool, error) {
	if through <= state.CursorID {
		return false, errors.New("invalid cursor")
	}
	result := DB.Model(&RiskState{}).Where("visitor_id=? AND cursor_id=?", state.VisitorID, state.CursorID).
		UpdateColumns(map[string]any{"cursor_id": through, "flags": gorm.Expr("flags | ?", flags)})
	return result.RowsAffected == 1, result.Error
}
