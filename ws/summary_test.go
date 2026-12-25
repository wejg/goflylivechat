package ws

import (
	"goflylivechat/models"
	"goflylivechat/tools"
	"os"
	"strings"
	"testing"
)

func TestSummaryResumeAndIsolation(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs isolated database")
	}
	id := tools.Uuid()
	v := models.Visitor{VisitorId: id, Name: "test", ToId: "test"}
	if err := models.DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	defer models.DB.Unscoped().Delete(&v)
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Message{})
	defer models.DB.Where("visitor_id=?", id).Delete(&models.SupportSummary{})
	if err := models.DB.Exec("INSERT INTO ai_support_summary(visitor_id,cursor_id,summary,retry_at) VALUES (?,0,'',0)", id).Error; err != nil {
		t.Fatal(err)
	}
	var last uint
	for i := 0; i < 60; i++ {
		m := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Status: "unread", Content: "测试 13812345678"}
		if i == 2 {
			m.Content = "设备型号 iPhone 13"
		}
		if err := models.DB.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		last = m.ID
	}
	list, ok := models.AIHistory(id, last)
	if !ok || len(list) != 50 {
		t.Fatal("history not 50")
	}
	calls := 0
	fake := func(old string, parts []string) (string, bool) {
		calls++
		if strings.Contains(strings.Join(parts, ""), "13812345678") {
			t.Fatal("unmasked")
		}
		if calls == 2 {
			return "", false
		}
		return old + "设备型号 iPhone 13", true
	}
	scanSummary(id, func() bool { return true }, fake)
	var state models.SupportSummary
	if err := models.DB.Where("visitor_id=?", id).First(&state).Error; err != nil || state.CursorID == 0 || state.CursorID >= last || state.RetryAt == 0 {
		t.Fatal("failed batch cursor", state, err)
	}
	scanSummary(id, func() bool { return true }, fake)
	if calls != 2 {
		t.Fatal("did not back off")
	}
	models.DB.Model(&state).UpdateColumn("retry_at", 0)
	scanSummary(id, func() bool { return true }, func(old string, parts []string) (string, bool) { return old, true })
	if err := models.DB.Where("visitor_id=?", id).First(&state).Error; err != nil || state.CursorID != last || !strings.Contains(state.Summary, "iPhone 13") {
		t.Fatal(state, err)
	}
	if models.GetSupportSummary(id, last) != "" || models.GetSupportSummary("other", last+1) != "" || models.GetSupportSummary(id, last+1) == "" {
		t.Fatal("future or foreign summary leaked")
	}
	m := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Status: "unread", Content: "新问题"}
	if err := models.DB.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	failures := 0
	for i := 0; i < 7; i++ {
		models.DB.Model(&state).UpdateColumn("retry_at", 0)
		scanSummary(id, func() bool { return true }, func(string, []string) (string, bool) { failures++; return "", false })
	}
	if failures != 5 {
		t.Fatal("unbounded retries", failures)
	}
	m.ID = 0
	if err := models.DB.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	models.DB.Model(&state).UpdateColumn("retry_at", 0)
	scanSummary(id, func() bool { return true }, func(string, []string) (string, bool) { failures++; return "", false })
	if failures != 6 {
		t.Fatal("new message did not resume summary", failures)
	}
}
