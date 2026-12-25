package models

import (
	"os"
	"testing"

	"goflylivechat/internal/assistant"
	"goflylivechat/tools"
)

func TestAIHandoff(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs disposable database")
	}
	old := AI()
	defer activeAI.Store(old)
	cfg := &assistant.Config{Enabled: true}
	activeAI.Store(cfg)
	v := Visitor{VisitorId: tools.Uuid(), ToId: "test-agent", Name: "AI test"}
	if err := DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	defer DB.Unscoped().Delete(&v)
	t.Setenv("GOFLY_APP_CHAT_ENABLED", "true")
	t.Setenv("GOFLY_APP_PUSH_ENABLED", "true")
	t.Setenv("GOFLY_APP_ID", "ai_test")
	if err := EnsureChatSchema(); err != nil {
		t.Fatal(err)
	}
	if err := DB.Exec("INSERT INTO app_visitor_mapping(app_id,user_id,visitor_id) VALUES('ai_test',?,?)", v.VisitorId, v.VisitorId).Error; err != nil {
		t.Fatal(err)
	}
	defer DB.Exec("DELETE FROM app_visitor_mapping WHERE visitor_id=?", v.VisitorId)
	defer DB.Exec("DELETE FROM app_push_outbox WHERE visitor_id=?", v.VisitorId)
	defer DB.Unscoped().Where("visitor_id=?", v.VisitorId).Delete(&Message{})
	save := func(kind, text string) uint {
		mid, created, err := SaveMessage(v.ToId, v.VisitorId, text, kind, tools.Uuid())
		if err != nil || !created {
			t.Fatal(err)
		}
		return mid
	}
	state := func() AIState { return FindVisitorByVistorId(v.VisitorId).AIState() }
	var mid uint
	for i := 0; i < 11; i++ {
		mid = save("visitor", "苹果")
	}
	list, ok := AIHistory(v.VisitorId, mid)
	if !ok || len(list) != 10 || list[0].ID != mid {
		t.Fatal("context window")
	}
	d := assistant.Decision{Reply: "技术排障"}
	for i := 0; i < 2; i++ {
		id, err := FinishAI(v, mid, cfg, d, "")
		if err != nil || (id != 0) != (i == 0) {
			t.Fatalf("duplicate reply %d %v", id, err)
		}
	}
	var count int
	if err := DB.Table("app_push_outbox").Where("visitor_id=?", v.VisitorId).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("expected one push: %d %v", count, err)
	}
	mid = save("visitor", "测试")
	save("kefu", "人工回复")
	if id, err := FinishAI(v, mid, cfg, d, ""); id != 0 || err != nil {
		t.Fatal("late AI reply", err)
	}
	if state().Mode != "human" {
		t.Fatal("manual message should take over")
	}
	mid = save("visitor", "新问题")
	if state().Mode != "human" {
		t.Fatal("manual takeover expired")
	}
	if err := SetManual(v.VisitorId, false); err != nil {
		t.Fatal(err)
	}
	if id, err := FinishAI(v, mid, cfg, d, ""); id != 0 || err != nil {
		t.Fatal("resumed an old message", err)
	}
	mid = save("visitor", "已经扣款但会员没到账")
	if state().Mode == "human" {
		t.Fatal("customer switched mode")
	}
	if err := SetManual(v.VisitorId, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := CreateFAQExchange(v.ToId, v.VisitorId, "问题", "答复", tools.Uuid()); err != ErrFAQPaused {
		t.Fatal("FAQ during manual mode", err)
	}
	if err := SetManual(v.VisitorId, false); err != nil {
		t.Fatal(err)
	}
	if id, err := FinishAI(v, mid, cfg, d, ""); id != 0 || err != nil {
		t.Fatal("late reply after toggling", err)
	}
	for _, action := range []string{"human", "lock", ""} {
		mid = save("visitor", "转人工")
		if _, err := FinishAI(v, mid, cfg, assistant.Decision{Action: action}, "需关注"); err != nil || state().Mode != "notice" {
			t.Fatal("unexpected takeover", err, state())
		}
		mid = save("visitor", "新的技术问题")
		if id, err := FinishAI(v, mid, cfg, d, ""); id == 0 || err != nil || state().Mode != "" {
			t.Fatal("next message blocked", err)
		}
	}
}

func TestKnowledgeMetadata(t *testing.T) {
	var cfg assistant.Config
	if err := loadKnowledge(&cfg, "# 隈影客服知识库 v3.0\r\n#### T01｜测试\n**可以这样回**：测试答复\n#### N05｜特殊\n**仅供人工回复**：内部信息"); err != nil {
		t.Fatal(err)
	}
	if cfg.Count != 1 || cfg.KnowledgeTitle != "隈影客服知识库 v3.0" {
		t.Fatal("incorrect title or count")
	}
	if loadKnowledge(&cfg, "bad") == nil || cfg.Count != 1 || cfg.KnowledgeTitle != "隈影客服知识库 v3.0" {
		t.Fatal("invalid import changed active knowledge")
	}
}

func TestLegacyWaitingOnlyAlerts(t *testing.T) {
	for _, mode := range []string{"locked", "waiting"} {
		v := Visitor{Model: Model{ID: 1}, AIMode: mode}
		if !v.CanReply(5) || v.AIState().Mode != "notice" {
			t.Fatal(mode)
		}
	}
	if (Visitor{Model: Model{ID: 1}, AIMode: "handling"}).CanReply(5) {
		t.Fatal("manual takeover lost")
	}
}
