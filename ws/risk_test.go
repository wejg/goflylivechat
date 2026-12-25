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
			return 1, true
		}
		return 0, true
	}
	scanRisk(id, cfg, func() bool { return true }, classify)
	state, err := models.LoadRisk(id)
	if err != nil || state.CursorID == 0 || state.CursorID >= last || state.Flags != 1 {
		t.Fatal("first batch", state, err)
	}
	if _, complete := models.PeekRisk(id, last); complete {
		t.Fatal("incomplete treated as complete")
	}
	previous := state
	scanRisk(id, cfg, func() bool { return true }, func(parts []any) (uint, bool) { return 0, true })
	state, err = models.LoadRisk(id)
	if err != nil || state.CursorID != last || state.Flags != (1|assistant.RiskUnknown) {
		t.Fatal("resume", state, err)
	}
	if _, complete := models.PeekRisk(id, last); !complete {
		t.Fatal("not complete")
	}
	if updated, err := models.AdvanceRisk(previous, last+1, 2); err != nil || updated {
		t.Fatal("stale scan overwrote newer cursor", err)
	}
	if _, complete := models.PeekRisk("other", last); complete {
		t.Fatal("cross visitor")
	}
}
