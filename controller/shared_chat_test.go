package controller_test

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jinzhu/gorm"
	"goflylivechat/models"
	"goflylivechat/tools"
	"goflylivechat/ws"
)

func TestConcurrentRetryPublishesOnceAndKeepsLatestPreview(t *testing.T) {
	f := newTransferFixture(t)
	id, key := f.visitor.VisitorId, tools.Uuid()
	type receipt struct {
		id      uint
		created bool
		err     error
	}
	results := make(chan receipt, 8)
	for i := 0; i < cap(results); i++ {
		go func() {
			mid, created, err := models.SaveMessage(f.to.Name, id, "first", "kefu", key)
			results <- receipt{mid, created, err}
		}()
	}
	var saved uint
	published := 0
	for i := 0; i < cap(results); i++ {
		r := <-results
		if r.err != nil || r.id == 0 || saved != 0 && saved != r.id {
			t.Errorf("receipt: %+v", r)
		}
		saved = r.id
		if r.created {
			published++
		}
	}
	if published != 1 || models.CountMessage("visitor_id=?", id) != 1 {
		t.Fatalf("published %d times", published)
	}
	content := strings.Repeat("字", 498) + "👍" + strings.Repeat("文", 501)
	next, created, err := models.SaveMessage(f.from.Name, id, content, "visitor", tools.Uuid())
	if err != nil || !created || next <= saved {
		t.Fatalf("long message %d %v", next, err)
	}
	if mid, created, err := models.SaveMessage(f.to.Name, id, "first", "kefu", key); err != nil || created || mid != saved {
		t.Fatalf("retry %d %v", mid, err)
	}
	preview := models.FindVisitorByVistorId(id).LastMessage
	if len([]rune(preview)) != 500 || !strings.HasPrefix(preview, "字") {
		t.Fatal("incorrect latest preview")
	}
	latest, err := models.FindLastMessage([]string{id, "missing"})
	if err != nil || len(latest) != 1 || latest[0].ID != next || latest[0].Content != content {
		t.Fatalf("latest message missing or truncated: %v", err)
	}
}

func TestAgentClaimsMatchCurrentAccountAndLifetime(t *testing.T) {
	f := newTransferFixture(t)
	now := time.Now().Unix()
	for _, tc := range []struct {
		id      uint
		created int64
		want    int
	}{
		{f.from.ID, now, 200}, {f.to.ID, now, 401}, {f.from.ID, now - 86400, 401}, {f.from.ID, now + 120, 401},
	} {
		token, err := tools.MakeToken(map[string]interface{}{"kefu_name": f.from.Name, "kefu_id": tc.id, "create_time": tc.created})
		if err != nil {
			t.Fatal(err)
		}
		for _, endpoint := range []string{"/kefuinfo", "/2/messagesPages?visitor_id=" + f.visitor.VisitorId} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", endpoint, nil)
			req.Header.Set("token", token)
			f.engine.ServeHTTP(w, req)
			var result struct{ Code int }
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Code != tc.want {
				t.Errorf("%s: code %d, want %d, err %v", endpoint, result.Code, tc.want, err)
			}
		}
	}
}

func TestAgentRegistrationRoleAndSerialization(t *testing.T) {
	f := newTransferFixture(t)
	name := "qa" + strings.ReplaceAll(tools.Uuid(), "-", "")[:12]
	t.Cleanup(func() {
		models.DB.Exec("DELETE FROM user_role WHERE user_id IN (SELECT id FROM user WHERE name=?)", name)
		models.DB.Unscoped().Where("name=?", name).Delete(&models.User{})
	})
	res := f.request(t, "POST", "/register", "agent", url.Values{"username": {name}, "password": {"new-agent-test-123"}, "nickname": {"Support"}})
	user := models.FindUser(name)
	if res.Code != 200 || user.ID == 0 || user.Password == "" || models.FindRoleByUserId(user.ID).RoleId != 2 {
		t.Fatalf("agent registration failed: %d", res.Code)
	}
	data, err := json.Marshal(user)
	if err != nil || strings.Contains(string(data), "password") || strings.Contains(string(data), user.Password) {
		t.Fatal("user serialization must omit password")
	}
}

func TestAgentRoleFailureRollsBackUser(t *testing.T) {
	newTransferFixture(t)
	name := "qa" + tools.Uuid()[:12]
	const callback = "test:fail_agent_role"
	injected := errors.New("cannot persist role")
	models.DB.Callback().Create().Before("gorm:create").Register(callback, func(scope *gorm.Scope) {
		if _, ok := scope.Value.(*models.User_role); ok {
			scope.Err(injected)
		}
	})
	defer models.DB.Callback().Create().Remove(callback)
	t.Cleanup(func() { models.DB.Unscoped().Where("name=?", name).Delete(&models.User{}) })
	id, err := models.CreateUser(name, "", "", "Role test")
	if id != 0 || !errors.Is(err, injected) || models.FindUser(name).ID != 0 {
		t.Fatalf("incomplete registration persisted: id=%d err=%v", id, err)
	}
}

func TestAgentReplacementReceivesMessagesAfterOldConnectionCloses(t *testing.T) {
	f := newTransferFixture(t)
	old := transferSocket(t, f.from.Name, "", false)
	server := httptest.NewServer(f.engine)
	defer server.Close()
	token, err := tools.MakeToken(map[string]interface{}{"kefu_name": f.from.Name, "kefu_id": f.from.ID, "create_time": time.Now().Unix()})
	if err != nil {
		t.Fatal(err)
	}
	current, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws_kefu?token="+url.QueryEscape(token), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	transferEvent(t, old, "close")
	if _, _, err := old.ReadMessage(); err == nil {
		t.Fatal("old connection still active")
	}
	ws.KefuMessage(f.visitor.VisitorId, "after reconnect", f.to, 42, "")
	var reply ws.ClientMessage
	if err := json.Unmarshal(transferEvent(t, current, "message"), &reply); err != nil || reply.MessageId != 42 {
		t.Fatalf("missing message after replacement: %v", err)
	}
}

func TestMessageParticipantsRespectRouteAndDeletion(t *testing.T) {
	f := newTransferFixture(t)
	form := url.Values{"type": {"visitor"}, "from_id": {f.visitor.VisitorId}, "to_id": {f.to.Name}, "content": {"test"}}
	send := func() int { return f.request(t, "POST", "/2/message", "", form).Code }
	if send() != 400 {
		t.Fatal("accepted wrong route")
	}
	form.Set("to_id", f.from.Name)
	if err := models.DB.Delete(&f.from).Error; err != nil {
		t.Fatal(err)
	}
	if send() != 400 {
		t.Fatal("accepted deleted agent")
	}
	if err := models.DB.Delete(&f.visitor).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := models.FindMessageParticipants(f.visitor.VisitorId, f.to.Name); err == nil {
		t.Fatal("returned deleted visitor")
	}
}
