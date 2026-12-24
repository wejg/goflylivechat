package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func socketPair(t *testing.T) (*User, *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err == nil {
			accepted <- conn
		}
	}))
	t.Cleanup(srv.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	server := <-accepted
	t.Cleanup(func() { client.Close(); server.Close() })
	return &User{Conn: server}, client
}

func TestFullQueueOnlyDisconnectsSlowAgent(t *testing.T) {
	slow, _ := socketPair(t)
	slow.Id = "slow"
	// A full channel with no consumer simulates a stalled write deterministically.
	slow.done = make(chan struct{})
	slow.out = make(chan frame, 1)
	slow.out <- frame{data: []byte("first")}
	fast, client := socketPair(t)
	fast.Id = "fast"
	stop := fast.StartWriter(false)
	defer stop()
	for _, agent := range []*User{slow, fast} {
		KefuList.Set(agent.Id, agent)
		defer KefuList.Delete(agent.Id)
	}
	BroadcastKefu([]byte("second"), "")
	BroadcastKefu([]byte("third"), "")
	select {
	case <-slow.done:
	default:
		t.Fatal("full queue did not close connection")
	}
	client.SetReadDeadline(time.Now().Add(time.Second))
	for _, want := range []string{"second", "third"} {
		_, msg, err := client.ReadMessage()
		if err != nil || string(msg) != want {
			t.Fatalf("healthy agent got %q, %v", msg, err)
		}
	}
}

func TestWriterStopsAndRejectsFurtherEnqueues(t *testing.T) {
	u, _ := socketPair(t)
	stop := u.StartWriter(true)
	stop()
	if err := WriteTo(u, []byte("late")); err != errDisconnected {
		t.Fatalf("late send: %v", err)
	}
}

func TestWriterDeliversPendingMessagesBeforeTerminalEvent(t *testing.T) {
	u, client := socketPair(t)
	u.Id = "visitor"
	stop := u.StartWriter(true)
	defer stop()
	if err := WriteJSON(u, TypeMessage{Type: "notice", Data: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := u.CloseWith("force_close"); err != nil {
		t.Fatal(err)
	}
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	for _, want := range []TypeMessage{{Type: "notice", Data: "first"}, {Type: "force_close", Data: "visitor"}} {
		var got TypeMessage
		if err := client.ReadJSON(&got); err != nil || got != want {
			t.Fatalf("got %+v, %v, want %+v", got, err, want)
		}
	}
	select {
	case <-u.done:
	case <-time.After(time.Second):
		t.Fatal("writer still active after terminal event")
	}
}
