package ws

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"goflylivechat/internal/assistant"
	"goflylivechat/models"
	"goflylivechat/tools"
)

func TestRiskRetryLimit(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("requires disposable database")
	}
	id := tools.Uuid()
	v := models.Visitor{VisitorId: id, Name: "test", ToId: "test"}
	if err := models.DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	defer models.DB.Unscoped().Delete(&v)
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Message{})
	defer models.DB.Where("visitor_id=?", id).Delete(&models.RiskState{})
	add := func() {
		if _, _, err := models.SaveMessage("test", id, "测试", "visitor", tools.Uuid()); err != nil {
			t.Fatal(err)
		}
	}
	add()
	calls := 0
	run := func() {
		if err := models.DB.Exec("UPDATE ai_risk_state SET retry_at=0 WHERE visitor_id=?", id).Error; err != nil {
			t.Fatal(err)
		}
		scanRisk(id, &assistant.Config{}, func() bool { return true }, func([]any) (uint, bool) { calls++; return 0, false })
	}
	for i := 0; i < models.MaxRiskAttempts+2; i++ {
		run()
	}
	if calls != models.MaxRiskAttempts {
		t.Fatal("unbounded retries", calls)
	}
	add()
	run()
	if calls != models.MaxRiskAttempts+1 {
		t.Fatal("new question did not resume", calls)
	}
}

func TestRiskScanBackfillAndResume(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs isolated database")
	}
	id := tools.Uuid()
	v := models.Visitor{VisitorId: id, ToId: "test", Name: "test"}
	if err := models.DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Visitor{})
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Message{})
	defer models.DB.Where("visitor_id=?", id).Delete(&models.RiskState{})
	var last uint
	for i := 0; i < 110; i++ {
		content := fmt.Sprintf("正常%d", i)
		if i == 1 {
			content = "手机号13812345678 旧风险"
		}
		if i == 26 {
			content = "attachment[{}]"
		}
		m := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Content: content, Status: "unread"}
		if err := models.DB.Create(&m).Error; err != nil {
			t.Fatal(err)
		}
		last = m.ID
	}
	cfg := &assistant.Config{}
	calls := 0
	classify := func(parts []any) (uint, bool) {
		calls++
		data, _ := json.Marshal(parts)
		if strings.Contains(string(data), "13812345678") {
			t.Fatal("unmasked data")
		}
		if calls == 2 {
			return 0, false
		}
		if strings.Contains(string(data), "旧风险") {
			return assistant.RiskFraud, true
		}
		return 0, true
	}
	scanRisk(id, cfg, func() bool { return true }, classify)
	state, err := models.LoadRisk(id)
	if err != nil || state.CursorID == 0 || state.CursorID >= last || state.Flags != assistant.RiskFraud {
		t.Fatal("first batch", state, err)
	}
	if _, complete := models.PeekRisk(id, last); complete {
		t.Fatal("incomplete treated as complete")
	}
	previous := state
	scanRisk(id, cfg, func() bool { return true }, classify)
	if calls != 2 || state.Failures != 1 || state.RetryAt == 0 {
		t.Fatal("backoff not applied", state, calls)
	}
	if err := models.DB.Model(&state).UpdateColumn("retry_at", 0).Error; err != nil {
		t.Fatal(err)
	}
	scanRisk(id, cfg, func() bool { return true }, func(parts []any) (uint, bool) { return 0, true })
	state, err = models.LoadRisk(id)
	if err != nil || state.CursorID != last || state.Flags != (assistant.RiskFraud|assistant.RiskUnknown) {
		t.Fatal("resume", state, err)
	}
	if _, complete := models.PeekRisk(id, last); complete || state.Failures != 0 {
		t.Fatal("unknown attachment reported complete or backoff not reset")
	}
	if updated, err := models.AdvanceRisk(previous, last+1, 2); err != nil || updated {
		t.Fatal("stale scan overwrote newer cursor", err)
	}
	if _, complete := models.PeekRisk("other", last); complete {
		t.Fatal("cross visitor")
	}
	// Politics risk must immediately lock the conversation to manual mode.
	m := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Content: "新敏感话题", Status: "unread"}
	if err := models.DB.Create(&m).Error; err != nil {
		t.Fatal(err)
	}
	scanRisk(id, cfg, func() bool { return true }, func(parts []any) (uint, bool) { return assistant.RiskPolitics, true })
	locked := models.FindVisitorByVistorId(id).AIState()
	if locked.Mode != "human" || locked.Reason == "" {
		t.Fatalf("politics risk did not lock visitor to manual: %+v", locked)
	}
	if err := models.SetManual(id, false); err != nil {
		t.Fatal(err)
	}
	if flags, _ := models.PeekRisk(id, m.ID); flags&assistant.RiskHardStop != 0 {
		t.Fatalf("resuming AI did not clear hard-stop risk flags: %d", flags)
	}
}
