package controller_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jinzhu/gorm"
	"goflylivechat/common"
	"goflylivechat/models"
	"goflylivechat/tools"
)

func TestAppFAQPersistsQuestionAndPlatformReplyOnce(t *testing.T) {
	f := newTransferFixture(t)
	if err := models.EnsureChatSchema(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLY_APP_CHAT_ENABLED", "true")
	t.Setenv("GOFLY_ENV", "development")
	t.Setenv("GOFLY_APP_PUBLIC_ORIGIN", "http://chat.local")
	t.Setenv("GOFLY_APP_PUSH_ENABLED", "false")
	token := tools.Uuid() + "1234567"
	session := models.AppVisitorSession{Hash: models.AppSessionHash(token), VisitorID: f.visitor.VisitorId, AppID: "test", UserID: "qa", SourceSessionID: "source", Platform: "ios", ExpiresAt: time.Now().Add(time.Hour), VerifiedUntil: time.Now().Add(time.Minute)}
	if err := models.DB.Create(&session).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { models.DB.Delete(&session) })
	key := tools.Uuid()
	form := url.Values{"type": {"visitor"}, "to_id": {f.from.Name}, "from_id": {f.visitor.VisitorId}, "faq_id": {"renew_membership"}, "client_message_id": {key}}
	request := func(method, path string, authenticated bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://chat.local"+path, strings.NewReader(form.Encode()))
		req.RemoteAddr = "192.0.2.179:1234"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "http://chat.local")
		req.Header.Set("platform", "android")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: common.AppVisitorCookie, Value: token})
		}
		w := httptest.NewRecorder()
		f.engine.ServeHTTP(w, req)
		return w
	}
	if w := request("POST", "/2/message", false); w.Code != 401 {
		t.Fatalf("unauthenticated FAQ send returned %d", w.Code)
	}
	form.Set("faq_id", "missing")
	if w := request("POST", "/2/message", true); !strings.Contains(w.Body.String(), `"code":400`) {
		t.Fatalf("invalid FAQ ID accepted: %s", w.Body.String())
	}
	form.Set("faq_id", "renew_membership")
	form.Set("content", "客户端伪造的内容")
	// A failed reply insert must roll back the question as well.
	callback := "test:fail_app_faq_reply"
	models.DB.Callback().Create().Before("gorm:create").Register(callback, func(scope *gorm.Scope) {
		if row, ok := scope.Value.(*models.Message); ok && row.AutoReplyType == "faq" {
			scope.Err(errors.New("injected FAQ reply insert failure"))
		}
	})
	w := request("POST", "/2/message", true)
	models.DB.Callback().Create().Remove(callback)
	if !strings.Contains(w.Body.String(), `"code":500`) || len(models.FindMessageByVisitorId(f.visitor.VisitorId)) != 0 {
		t.Fatalf("failed FAQ left a partial conversation: %s", w.Body.String())
	}
	var questionID, replyID uint
	for attempt := 0; attempt < 2; attempt++ {
		w := request("POST", "/2/message", true)
		var response struct {
			Code   int `json:"code"`
			Result struct {
				MessageID uint `json:"message_id"`
				Reply     struct {
					MessageID uint   `json:"message_id"`
					Content   string `json:"content"`
					Kind      string `json:"auto_reply_type"`
				} `json:"auto_reply"`
			} `json:"result"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Code != 200 || response.Result.MessageID == 0 || response.Result.Reply.Kind != "faq" || !strings.Contains(response.Result.Reply.Content, "Apple") {
			t.Fatalf("wrong FAQ receipt for iOS session: %s", w.Body.String())
		}
		if attempt == 0 {
			questionID, replyID = response.Result.MessageID, response.Result.Reply.MessageID
		} else if questionID != response.Result.MessageID || replyID != response.Result.Reply.MessageID {
			t.Fatalf("retry changed the persisted exchange: %s", w.Body.String())
		}
	}
	var history transferResponse
	w = request("GET", "/2/messagesPages?visitor_id="+f.visitor.VisitorId, true)
	if err := json.Unmarshal(w.Body.Bytes(), &history); err != nil || history.Code != 200 || len(history.Result.List) != 2 {
		t.Fatalf("FAQ history did not contain exactly two messages: %s", w.Body.String())
	}
	reply, question := history.Result.List[0], history.Result.List[1]
	if question.ClientMessageID == nil || *question.ClientMessageID != key || reply.ClientMessageID != nil {
		t.Fatal("visitor history must only include the visitor's own receipt")
	}
	if question.ID != questionID || question.MesType != "visitor" || question.Content != "会员如何续费？" || reply.ID != replyID || reply.MesType != "kefu" || reply.AutoReplyType != "faq" || !strings.Contains(reply.Content, "Apple") {
		t.Fatalf("FAQ history lost its question or reply: %+v", history.Result.List)
	}
}
