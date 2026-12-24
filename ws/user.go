package ws

import (
	"encoding/json"
	"github.com/gin-gonic/gin"
	"goflylivechat/middleware"
	"goflylivechat/models"
	"log"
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
	kefu := &User{Id: kefuInfo.Name, Name: kefuInfo.Nickname, Avator: kefuInfo.Avator, Conn: conn}
	stopWriter := kefu.StartWriter(false)
	defer stopWriter()
	AddKefuToList(kefu)
	defer KefuList.DeleteIf(kefu.Id, kefu)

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
func AddKefuToList(kefu *User) {
	old := KefuList.Set(kefu.Id, kefu)
	if old != nil && old != kefu && old.Conn != nil {
		_ = old.CloseWith("close")
	}
}

func OneKefuMessage(toID string, data []byte) {
	agent, _ := KefuList.Get(toID)
	_ = WriteTo(agent, data)
}

func BroadcastKefu(data []byte, except string) {
	for _, agent := range KefuList.Snapshot() {
		if agent != nil && agent.Id != except {
			_ = WriteTo(agent, data)
		}
	}
}

func NotifyRead(sender string) {
	data, _ := json.Marshal(TypeMessage{Type: "teamRead"})
	BroadcastKefu(data, sender)
}

func KefuMessage(visitorId, content string, kefuInfo models.User, messageID uint, clientMessageID string) {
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
