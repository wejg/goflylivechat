package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"goflylivechat/common"
)

func TestVisitorHeartbeatReportsTeamPresence(t *testing.T) {
	const agent = "heartbeat-presence-test-agent"
	connected := make(chan *User, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		connected <- &User{Conn: conn, To_id: "different-agent"}
	}))
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	visitor := <-connected
	stopWriter := visitor.StartWriter(true)
	defer stopWriter()
	user := &User{Id: agent, Conn: visitor.Conn}
	defer RemoveKefuFromList(user)
	for _, online := range []bool{false, true, false} {
		if online {
			AddKefuToList(user)
		} else {
			RemoveKefuFromList(user)
		}
		visitor.handleFrame([]byte(`{"type":"ping"}`), true)
		client.SetReadDeadline(time.Now().Add(time.Second))
		var reply struct {
			Type string `json:"type"`
			Data struct {
				Online      bool  `json:"online"`
				ServiceOpen *bool `json:"service_open"`
			} `json:"data"`
		}
		if err := client.ReadJSON(&reply); err != nil {
			t.Fatal(err)
		}
		if reply.Type != "pong" || reply.Data.Online != online {
			t.Fatalf("online=%v: got %+v", online, reply)
		}
		if reply.Data.ServiceOpen == nil || *reply.Data.ServiceOpen != common.IsServiceTime(time.Now()) {
			t.Fatalf("incorrect service hours: %+v", reply.Data)
		}
	}
}
