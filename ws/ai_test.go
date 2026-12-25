package ws

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goflylivechat/internal/assistant"
	"goflylivechat/models"
	"goflylivechat/tools"
)

func TestAIImageScope(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs disposable database")
	}
	t.Setenv("GOFLY_APP_CHAT_ENABLED", "true")
	if err := models.EnsureUploadSchema(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "test.png")
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	id := tools.Uuid()
	up, err := models.RecordPrivateUpload(path, "test.png", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer models.DB.Delete(&up)
	if err := models.DB.Model(&up).UpdateColumn("ai_allowed", true).Error; err != nil {
		t.Fatal(err)
	}
	content := "img[/attachments/" + up.ID + "]"
	if imageData("other", content, 0) != "" {
		t.Fatal("wrong visitor")
	}
	list := []models.Message{{MesType: "visitor", VisitorId: id, Content: content}, {MesType: "visitor", Content: "13812345678"}}
	if _, _, why := prepareAI(&assistant.Config{}, list); why == "" {
		t.Fatal("images disabled")
	}
	turns, _, why := prepareAI(&assistant.Config{Images: true}, list)
	data, _ := json.Marshal(turns)
	if why != "" || !strings.Contains(string(data), "data:image/png;base64,") || strings.Contains(string(data), up.ID) || strings.Contains(string(data), "13812345678") {
		t.Fatal("image request privacy", why)
	}
	list = []models.Message{{MesType: "visitor", VisitorId: id, Content: "刚才这张图是什么意思？"}, list[0]}
	list[0].CreatedAt = time.Now()
	list[1].CreatedAt = list[0].CreatedAt.Add(-time.Minute)
	check := func(want bool) {
		turns, _, why := prepareAI(&assistant.Config{Images: true}, list)
		data, _ := json.Marshal(turns)
		if why != "" || strings.Contains(string(data), "image_url") != want {
			t.Fatal("follow-up image", want, why)
		}
	}
	check(true)
	list[1].CreatedAt = list[0].CreatedAt.Add(-11 * time.Minute)
	check(false)
	list[1].CreatedAt = list[0].CreatedAt
	if err := models.DB.Model(&up).UpdateColumn("ai_allowed", false).Error; err != nil {
		t.Fatal(err)
	}
	check(false)
	parts, incomplete := riskParts(id, list, true)
	raw, _ := json.Marshal(parts)
	if !incomplete || strings.Contains(string(raw), "image_url") {
		t.Fatal("protected upload sent to classifier")
	}
}

func TestReviewHistoryIncludesEarlierMessagesAndImages(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs disposable database")
	}
	t.Setenv("GOFLY_APP_CHAT_ENABLED", "true")
	if err := models.EnsureUploadSchema(); err != nil {
		t.Fatal(err)
	}
	id := tools.Uuid()
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\n"), 0600); err != nil {
		t.Fatal(err)
	}
	up, err := models.RecordPrivateUpload(path, "image.png", id, "")
	if err != nil {
		t.Fatal(err)
	}
	defer models.DB.Delete(&up)
	if err := models.DB.Model(&up).UpdateColumn("ai_allowed", true).Error; err != nil {
		t.Fatal(err)
	}
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Message{})
	for _, content := range []string{"手机号13812345678", "img[/attachments/" + up.ID + "]", "请继续"} {
		row := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Content: content, Status: "unread"}
		if err := models.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var latest models.Message
	if err := models.DB.Where("visitor_id=?", id).Order("id desc").First(&latest).Error; err != nil {
		t.Fatal(err)
	}
	parts, ok := reviewHistory(id, latest.ID, true)
	data, _ := json.Marshal(parts)
	if !ok || !strings.Contains(string(data), "data:image/png;base64,") || strings.Contains(string(data), "13812345678") || !strings.Contains(string(data), "请继续") {
		t.Fatal("incomplete or unmasked history")
	}
	withoutImage, ok := reviewHistory(id, latest.ID, false)
	encoded, _ := json.Marshal(withoutImage)
	if !ok || strings.Contains(string(encoded), "data:image/") || !strings.Contains(string(encoded), "历史图片未送审") {
		t.Fatal("disabled image recognition was bypassed or not disclosed")
	}
	if _, ok := reviewHistory("other", latest.ID, true); ok {
		t.Fatal("cross-visitor history accepted")
	}
}

func TestReviewHistoryRollsForwardWithoutDeletingMessages(t *testing.T) {
	if os.Getenv("GOFLY_TEST_DB") != "1" {
		t.Skip("needs disposable database")
	}
	id := tools.Uuid()
	defer models.DB.Unscoped().Where("visitor_id=?", id).Delete(&models.Message{})
	var current uint
	for i := 0; i < 501; i++ {
		content := fmt.Sprintf("消息%03d", i)
		if i == 475 {
			content = "attachment[{\"path\":\"/file\"}]"
		}
		row := models.Message{VisitorId: id, KefuId: "test", MesType: "visitor", Content: content, Status: "unread"}
		if err := models.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		current = row.ID
	}
	parts, ok := reviewHistory(id, current, true)
	data, _ := json.Marshal(parts)
	if !ok || !strings.Contains(string(data), "消息500") || !strings.Contains(string(data), "消息451") || strings.Contains(string(data), "消息450") || !strings.Contains(string(data), "更早的消息未送审") || !strings.Contains(string(data), "历史附件未送审") {
		t.Fatal("wrong review window")
	}
	var count int
	if err := models.DB.Model(&models.Message{}).Where("visitor_id=?", id).Count(&count).Error; err != nil || count != 501 {
		t.Fatal("history changed", count, err)
	}
	if _, ok := reviewHistory(id, current+1, true); ok {
		t.Fatal("missing trigger accepted")
	}
}

func TestCountRecentRedirects(t *testing.T) {
	list := []models.Message{
		{Model: models.Model{ID: 15}, MesType: "visitor", Content: "今天天气"},
		{Model: models.Model{ID: 14}, MesType: "kefu", AutoReplyType: "ai", Content: assistant.RedirectText},
		{Model: models.Model{ID: 13}, MesType: "kefu", AutoReplyType: "", Content: assistant.RedirectText},
		{Model: models.Model{ID: 12}, MesType: "kefu", AutoReplyType: "ai", Content: "请检查网络"},
		{Model: models.Model{ID: 10}, MesType: "kefu", AutoReplyType: "ai", Content: assistant.RedirectText},
	}
	if got := countRecentRedirects(list, 10); got != 1 {
		t.Fatalf("expected 1 redirect after id 10, got %d", got)
	}
	if got := countRecentRedirects(list, 0); got != 2 {
		t.Fatalf("expected 2 redirects after id 0, got %d", got)
	}
}
