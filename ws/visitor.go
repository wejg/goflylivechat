package ws

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"goflylivechat/common"
	"goflylivechat/middleware"
	"goflylivechat/models"
	"hash/maphash"
	"log"
	"sync"
	"time"
)

// Serialize presence transitions for the same visitor without a global I/O lock.
var presenceLocks [256]sync.Mutex
var presenceSeed = maphash.MakeSeed()

func presenceLock(id string) *sync.Mutex {
	return &presenceLocks[byte(maphash.String(presenceSeed, id))]
}

func CloseAppSession(hash string) {
	for _, user := range ClientList.Snapshot() {
		if user.AppSessionHash == hash && user.Conn != nil {
			_ = user.Conn.Close()
		}
	}
}

func watchAppSession(ctx context.Context, user *User, initial *models.AppVisitorSession) {
	session := initial
	for {
		// Refresh early enough that the five-second source timeout cannot outlive the lease.
		deadline := session.VerifiedUntil
		expireOnly := !session.ExpiresAt.After(deadline)
		if !expireOnly {
			deadline = deadline.Add(-10 * time.Second)
		}
		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if expireOnly {
			_ = user.Conn.Close()
			return
		}
		next, err := models.RefreshAppSessionHash(ctx, user.AppSessionHash)
		if err != nil {
			_ = user.Conn.Close()
			return
		}
		session = next
	}
}

func removeVisitorConnection(user *User) {
	mu := presenceLock(user.Id)
	mu.Lock()
	defer mu.Unlock()
	if ClientList.DeleteIf(user.Id, user) {
		VisitorOffline("", user.Id, user.Name)
	}
}

func NewVisitorServer(c *gin.Context) {
	visitorID := c.Query("visitor_id")
	var appSession *models.AppVisitorSession
	if common.AppChatEnabled() {
		if !common.AppSameOrigin(c.Request) {
			c.JSON(403, gin.H{"code": 403, "msg": "来源验证失败"})
			return
		}
		var err error
		appSession, err = models.CurrentAppVisitor(c.Request)
		if err != nil {
			middleware.AppSessionFailure(c, err)
			return
		}
		if visitorID != "" && visitorID != appSession.VisitorID {
			c.JSON(403, gin.H{"code": 403, "msg": "无权访问"})
			return
		}
		visitorID = appSession.VisitorID
	}
	visitorInfo := models.FindVisitorByVistorId(visitorID)
	if visitorInfo.VisitorId == "" {
		c.JSON(200, gin.H{"code": 400, "msg": "访客不存在"})
		return
	}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		log.Print("upgrade:", err)
		return
	}
	conn.SetReadLimit(wsReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
	user := &User{
		Conn:       conn,
		Name:       visitorInfo.DisplayName(),
		Avator:     visitorInfo.Avator,
		Id:         visitorInfo.VisitorId,
		To_id:      visitorInfo.ToId,
		UpdateTime: time.Now(),
	}
	if appSession != nil {
		user.AppSessionHash = appSession.Hash
	}
	stopWriter := user.StartWriter(true)
	defer stopWriter()
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	if appSession != nil {
		go watchAppSession(ctx, user, appSession)
	}
	lastID := AddVisitorToList(user)
	defer removeVisitorConnection(user)
	if c.Query("sync") == "1" && (models.AIEnabled() || visitorInfo.AIMode != "") {
		sendAIState(user, models.FindVisitorByVistorId(user.Id).AIState())
	}
	// The initial history request may have finished before this socket was registered.
	if c.Query("sync") == "1" {
		_ = WriteJSON(user, TypeMessage{Type: "historySync", Data: lastID})
	}
	for {
		_, receive, err := conn.ReadMessage()
		if err != nil {
			log.Println(err)
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(wsReadTimeout))
		user.handleFrame(receive, true)
	}
}

func AddVisitorToList(user *User) uint {
	mu := presenceLock(user.Id)
	mu.Lock()
	defer mu.Unlock()
	old := ClientList.Set(user.Id, user)
	models.UpdateVisitorStatus(user.Id, 1)
	if old != nil && old != user && old.Conn != nil {
		_ = old.CloseWith("close")
	}
	return notifyOnline("", user.Id, user.Name, user.Avator)
}

func notifyAgents(target, kind string, data map[string]string) {
	payload, _ := json.Marshal(TypeMessage{Type: kind, Data: data})
	if target == "" {
		BroadcastKefu(payload, "")
	} else {
		OneKefuMessage(target, payload)
	}
}

func VisitorOnline(target string, visitor models.Visitor) {
	notifyOnline(target, visitor.VisitorId, visitor.DisplayName(), visitor.Avator)
}

func notifyOnline(target, id, name, avatar string) uint {
	msg := models.FindLastMessageByVisitorId(id)
	last := msg.Content
	if last == "" {
		last = "new visitor"
	}
	notifyAgents(target, "userOnline", map[string]string{"uid": id, "username": name, "avator": avatar, "last_message": last})
	return msg.ID
}

func VisitorOffline(target, id, name string) {
	models.UpdateVisitorStatus(id, 0)
	VisitorRemoved(target, id, name)
}

func VisitorRemoved(target, id, name string) {
	notifyAgents(target, "userOffline", map[string]string{"uid": id, "name": name})
}

func VisitorNotice(visitorId string, notice string) {
	visitor, ok := ClientList.Get(visitorId)
	if !ok || visitor == nil {
		return
	}
	_ = WriteJSON(visitor, TypeMessage{Type: "notice", Data: notice})
}
func VisitorMessage(visitorId, content string, kefuInfo models.User, messageID uint, replyType ...string) {
	visitor, ok := ClientList.Get(visitorId)
	if !ok || visitor == nil {
		return
	}
	autoReplyType := ""
	if len(replyType) > 0 {
		autoReplyType = replyType[0]
	}
	_ = WriteJSON(visitor, TypeMessage{
		Type: "message",
		Data: ClientMessage{
			MessageId:     messageID,
			AutoReplyType: autoReplyType,
			Name:          kefuInfo.Nickname,
			Avator:        kefuInfo.Avator,
			Id:            visitor.RouteTo(), // 兼容按此字段设置下一条消息收件人的访客端。
			Time:          time.Now().UTC().Format(time.RFC3339),
			ToId:          visitorId,
			Content:       content,
			IsKefu:        "no",
		},
	})
}
func VisitorAutoReply(vistorInfo models.Visitor, kefuInfo models.User, content string, visitorMessageID uint) {
	reply := models.FindReplyItemByUserIdTitle(kefuInfo.Name, content)
	if reply.Content != "" {
		time.Sleep(1 * time.Second)
		messageID, err := models.CreateAutoReply(kefuInfo.Name, vistorInfo.VisitorId, reply.Content, "keyword", visitorMessageID)
		if err != nil || messageID == 0 {
			return
		}
		VisitorMessage(vistorInfo.VisitorId, reply.Content, kefuInfo, messageID, "keyword")
		KefuMessage(vistorInfo.VisitorId, reply.Content, kefuInfo, messageID, "")
		return
	}
	serviceOpen := common.IsServiceTime(time.Now())
	if TeamOnline() {
		return
	}
	replyContent := common.ServiceHoursMessage
	if serviceOpen {
		replyContent = models.FindConfigByUserId(kefuInfo.Name, "OfflineMessage").ConfValue
	}
	if replyContent == "" {
		return
	}
	time.Sleep(1 * time.Second)
	if common.IsServiceTime(time.Now()) != serviceOpen || TeamOnline() {
		return
	}
	messageID, err := models.CreateAutoReply(kefuInfo.Name, vistorInfo.VisitorId, replyContent, "offline", visitorMessageID)
	if err != nil || messageID == 0 {
		return
	}
	VisitorMessage(vistorInfo.VisitorId, replyContent, kefuInfo, messageID, "offline")
	KefuMessage(vistorInfo.VisitorId, replyContent, kefuInfo, messageID, "")
}
