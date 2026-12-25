package ws

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"goflylivechat/middleware"
	"goflylivechat/models"
	"log"
	"sync"
	"time"
)

func NewKefuServer(c *gin.Context) {
	kefuInfo := middleware.CurrentAgent(c)
	if kefuInfo.ID == 0 {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "用户不存在",
		})
		return
	}

	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Print("upgrade:", err)
		return
	}
	// Reconnect with the latest browser token when this handshake expires.
	expiry := time.Unix(c.GetInt64("agent_expires_at"), 0)
	timer := time.AfterFunc(time.Until(expiry), func() { _ = conn.Close() })
	defer timer.Stop()
	conn.SetReadLimit(wsReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	kefu := &User{
		Id: kefuInfo.Name, Name: kefuInfo.Nickname, Avator: kefuInfo.Avator, Conn: conn,
		agentSession: c.GetString("agent_session"), agentLoginAt: c.GetInt64("agent_login_at"),
	}
	stopWriter := kefu.StartWriter(false)
	defer stopWriter()
	AddKefuToList(kefu)
	defer RemoveKefuFromList(kefu)

	for {
		_, receive, err := conn.ReadMessage()
		if err != nil {
			log.Println("ws/user.go ", err)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		kefu.handleFrame(receive, false)
	}
}

// One login per account, with a socket for each open page.
type agentGroup struct {
	session string
	loginAt int64
	pages   map[*User]struct{}
}

var agentsMu sync.RWMutex
var agents = make(map[string]*agentGroup)

func AddKefuToList(kefu *User) {
	agentsMu.Lock()
	old := agents[kefu.Id]
	if old != nil && kefu.agentSession != "" && old.session == kefu.agentSession {
		old.pages[kefu] = struct{}{}
		old.loginAt = max(old.loginAt, kefu.agentLoginAt)
		agentsMu.Unlock()
		return
	}
	// An offline browser may have missed the close event and retry after a newer login.
	if old != nil && old.loginAt > kefu.agentLoginAt {
		agentsMu.Unlock()
		_ = kefu.CloseWith("close")
		return
	}
	agents[kefu.Id] = &agentGroup{session: kefu.agentSession, loginAt: kefu.agentLoginAt, pages: map[*User]struct{}{kefu: {}}}
	agentsMu.Unlock()
	if old != nil {
		for previous := range old.pages {
			_ = previous.CloseWith("close")
		}
	}
}

func RemoveKefuFromList(kefu *User) {
	agentsMu.Lock()
	defer agentsMu.Unlock()
	if group := agents[kefu.Id]; group != nil {
		delete(group.pages, kefu)
		if len(group.pages) == 0 {
			delete(agents, kefu.Id)
		}
	}
}

func (group *agentGroup) send(data []byte) {
	for agent := range group.pages {
		_ = WriteTo(agent, data)
	}
}

func OneKefuMessage(toID string, data []byte) {
	agentsMu.RLock()
	defer agentsMu.RUnlock()
	if group := agents[toID]; group != nil {
		group.send(data)
	}
}

func BroadcastKefu(data []byte, except string) {
	agentsMu.RLock()
	defer agentsMu.RUnlock()
	for name, group := range agents {
		if name != except {
			group.send(data)
		}
	}
}

func NotifyRead(sender string) {
	data, _ := json.Marshal(TypeMessage{Type: "teamRead"})
	BroadcastKefu(data, sender)
}

func KefuMessage(visitorId, content string, kefuInfo models.User, messageID uint, clientMessageID string, autoType ...string) {
	reply := ClientMessage{
		MessageId:       messageID,
		ClientMessageID: clientMessageID,
		Name:            kefuInfo.Nickname,
		Avator:          kefuInfo.Avator,
		Id:              visitorId,
		Time:            time.Now().UTC().Format(time.RFC3339),
		ToId:            visitorId,
		Content:         content,
		IsKefu:          "yes",
	}
	if len(autoType) > 0 {
		reply.AutoReplyType = autoType[0]
	}
	except := ""
	if clientMessageID != "" {
		except = kefuInfo.Name
		data, _ := json.Marshal(TypeMessage{Type: "message", Data: reply})
		OneKefuMessage(kefuInfo.Name, data)
		reply.ClientMessageID = ""
	}
	data, _ := json.Marshal(TypeMessage{Type: "message", Data: reply})
	BroadcastKefu(data, except)
}

// 给客服客户端发送消息判断客户端是否在线
func SendPingToKefuClient() {
	data, _ := json.Marshal(TypeMessage{Type: "many pong"})
	BroadcastKefu(data, "")
}
