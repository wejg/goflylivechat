package models

type SupportSummary struct {
	VisitorID     string `gorm:"primary_key"`
	CursorID      uint
	Summary       string
	RetryAt       int64
	Failures      uint
	FailedThrough uint
}

func (SupportSummary) TableName() string { return "ai_support_summary" }

func GetSupportSummary(id string, before uint) string {
	if DB == nil {
		return ""
	}
	var row SupportSummary
	if DB.Where("visitor_id=? AND cursor_id<?", id, before).First(&row).Error != nil {
		return ""
	}
	return row.Summary
}
