package ws

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"goflylivechat/common"
	"goflylivechat/internal/registry"
	"goflylivechat/models"
	"goflylivechat/tools"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type User struct {
	Conn           *websocket.Conn
	Name           string
	Id             string
	Avator         string
	To_id          string
	Role_id        string
	Mux            sync.Mutex
	UpdateTime     time.Time
	AppSessionHash string
	agentSession   string
	agentLoginAt   int64
	out            chan frame
	done           chan struct{}
	stopOnce       sync.Once
}

func (u *User) Touch() {
	u.Mux.Lock()
	u.UpdateTime = time.Now()
	u.Mux.Unlock()
}

func (u *User) LastUpdate() time.Time {
	u.Mux.Lock()
	updated := u.UpdateTime
	u.Mux.Unlock()
	return updated
}

func (u *User) RouteTo() string {
	u.Mux.Lock()
	toID := u.To_id
	u.Mux.Unlock()
	return toID
}

func (u *User) SetRouteTo(toID string) {
	u.Mux.Lock()
	u.To_id = toID
	u.Mux.Unlock()
}

type TypeMessage struct {
	Type interface{} `json:"type"`
	Data interface{} `json:"data"`
}
type ClientMessage struct {
	ClientMessageID string `json:"client_message_id,omitempty"`
	MessageId       uint   `json:"message_id,omitempty"`
	Name            string `json:"name"`
	Avator          string `json:"avator"`
	Id              string `json:"id"`
	VisitorId       string `json:"visitor_id"`
	Group           string `json:"group"`
	Time            string `json:"time"`
	ToId            string `json:"to_id"`
	Content         string `json:"content"`
	City            string `json:"city"`
	ClientIp        string `json:"client_ip"`
	Refer           string `json:"refer"`
	IsKefu          string `json:"is_kefu"`
	AutoReplyType   string `json:"auto_reply_type,omitempty"`
}

var ClientList = registry.New[*User]()

const (
	wsReadLimit    = 16 * 1024
	wsReadTimeout  = 90 * time.Second
	wsWriteTimeout = 10 * time.Second
)

// IsKefuOnline reports whether the客服 currently has a live WebSocket connection.
func IsKefuOnline(name string) bool {
	agentsMu.RLock()
	defer agentsMu.RUnlock()
	return agents[name] != nil
}

func onlineAgentCount() int {
	agentsMu.RLock()
	defer agentsMu.RUnlock()
	return len(agents)
}

func TeamOnline() bool { return onlineAgentCount() > 0 }

var upgrader = websocket.Upgrader{}

func init() {
	upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin: func(r *http.Request) bool {
			return common.IsAllowedOrigin(r.Header.Get("Origin"))
		},
	}
}
func SendServerJiang(title string, content string, domain string) string {
	noticeServerJiang, err := strconv.ParseBool(models.FindConfig("NoticeServerJiang"))
	serverJiangAPI := models.FindConfig("ServerJiangAPI")
	if err != nil || !noticeServerJiang || serverJiangAPI == "" {
		return ""
	}
	sendStr := fmt.Sprintf("%s%s", title, content)
	desp := title + ":" + content + "[登录](http://" + domain + "/main)"
	url := serverJiangAPI + "?text=" + sendStr + "&desp=" + desp
	return tools.Get(url)
}

// Each reader processes only its own input. A slow client cannot stall a shared dispatcher.
func (u *User) handleFrame(raw []byte, visitor bool) {
	var msg struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	switch msg.Type {
	case "ping":
		// The writer checks the App lease immediately before sending the pong.
		if visitor {
			u.Touch()
		}
		_ = WriteJSON(u, TypeMessage{Type: "pong", Data: map[string]bool{
			"online": TeamOnline(), "service_open": common.IsServiceTime(time.Now()),
		}})
	case "inputing":
		if !visitor || !tools.LimitFreqSingle("inputing:"+u.Id, 1, 2) {
			return
		}
		if u.AppSessionHash != "" && !models.AppSessionLeaseValid(u.AppSessionHash) {
			u.disconnect()
			return
		}
		data := map[string]string{"from": u.Id, "to": u.RouteTo()}
		if u.AppSessionHash == "" {
			var input struct {
				Content string `json:"content"`
			}
			if json.Unmarshal(msg.Data, &input) != nil {
				return
			}
			data["content"] = input.Content
		}
		payload, _ := json.Marshal(TypeMessage{Type: "inputing", Data: data})
		BroadcastKefu(payload, "")
	case "kfOnline", "kfConnect":
		if visitor {
			return
		}
		var data struct {
			ToId string `json:"to_id"`
		}
		if json.Unmarshal(msg.Data, &data) != nil || data.ToId == "" {
			return
		}
		guest, ok := ClientList.Get(data.ToId)
		if !ok || guest == nil || guest.RouteTo() != u.Id {
			return
		}
		_ = WriteJSON(guest, TypeMessage{Type: "kfOnline", Data: map[string]interface{}{
			"id": u.Id, "name": u.Name, "avator": u.Avator, "service_open": common.IsServiceTime(time.Now()),
		}})
	}
}

func UpdateVisitorUser(visitorId string, toId string) {
	guest, ok := ClientList.Get(visitorId)
	if ok && guest != nil {
		guest.SetRouteTo(toId)
		_ = WriteJSON(guest, TypeMessage{Type: "transfer", Data: toId})
	}
}
