package controller_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"goflylivechat/models"
	"goflylivechat/tools"
)

func TestAgentSessionRollingMonth(t *testing.T) {
	f := newTransferFixture(t)
	t.Setenv("GOFLY_APP_CHAT_ENABLED", "true")
	t.Setenv("GOFLY_APP_PUBLIC_ORIGIN", "https://chat.test")
	t.Setenv("GOFLY_ENV", "production")
	const day = 24 * 60 * 60
	const origin = "https://chat.test"
	const password = "test-agent-session"
	hashed, err := tools.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.UpdateUserPass(f.from.Name, hashed); err != nil {
		t.Fatal(err)
	}
	post := func(path, token, source string) *httptest.ResponseRecorder {
		form := url.Values{}
		if path == "/check" {
			form.Set("username", f.from.Name)
			form.Set("password", password)
		}
		req := httptest.NewRequest("POST", origin+path, strings.NewReader(form.Encode()))
		req.RemoteAddr = "192.0.2.175:1234"
		req.Header.Set("Origin", source)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("token", token)
		w := httptest.NewRecorder()
		f.engine.ServeHTTP(w, req)
		return w
	}
	check := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		var res struct {
			Code   int
			Result struct{ Token string }
		}
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Code != 200 {
			t.Fatalf("session rejected: %d", res.Code)
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].MaxAge != 30*day || cookies[0].Value != res.Result.Token || !cookies[0].Secure || !cookies[0].HttpOnly {
			t.Fatal("cookie did not track the renewed credential")
		}
		claims := tools.ParseToken(res.Result.Token)
		if claims == nil || claims["kefu_name"] != f.from.Name || claims["exp"].(float64)-claims["create_time"].(float64) != 30*day {
			t.Fatal("unexpected identity or expiry")
		}
		return res.Result.Token
	}
	check(post("/check", "", origin))
	tokenAt := func(age int64, legacy bool) string {
		created := time.Now().Unix() - age
		claims := map[string]interface{}{"kefu_name": f.from.Name, "kefu_id": f.from.ID, "create_time": created}
		if !legacy {
			claims["exp"] = created + 30*day
		}
		token, err := tools.MakeToken(claims)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	for _, token := range []string{tokenAt(29*day, false), tokenAt(day-60, true)} {
		if check(post("/agent/session", token, origin)) == token {
			t.Fatal("old token returned")
		}
		if post("/agent/session", token, "https://other.test").Code != http.StatusForbidden {
			t.Fatal("cross-origin renewal accepted")
		}
	}
	for _, token := range []string{tokenAt(30*day, false), tokenAt(day, true), ""} {
		w := post("/agent/session", token, origin)
		if len(w.Result().Cookies()) != 0 || strings.Contains(w.Body.String(), `"code":200`) {
			t.Fatal("expired session renewed")
		}
	}
}

func TestAgentSocketExpiresDespiteHeartbeat(t *testing.T) {
	f := newTransferFixture(t)
	server := httptest.NewServer(f.engine)
	defer server.Close()
	now := time.Now().Unix()
	token, err := tools.MakeToken(map[string]interface{}{"kefu_name": f.from.Name, "kefu_id": f.from.ID, "create_time": now, "exp": now + 2})
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws_kefu?token="+url.QueryEscape(token), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(map[string]string{"type": "ping"}); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, _, err = conn.ReadMessage()
		if err != nil {
			break
		}
	}
	if timeout, ok := err.(interface{ Timeout() bool }); ok && timeout.Timeout() {
		t.Fatal("expired connection remained open")
	}
	if time.Now().Unix() < now+2 {
		t.Fatal("connection closed before expiration")
	}
}
