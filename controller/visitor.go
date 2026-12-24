package controller

import (
	"encoding/json"
	"fmt"
	"github.com/gin-gonic/gin"
	"goflylivechat/common"
	"goflylivechat/models"
	"goflylivechat/tools"
	"goflylivechat/ws"
	"strconv"
	"time"
)

func PostVisitorLogin(c *gin.Context) {
	if common.AppChatEnabled() {
		c.JSON(403, gin.H{"code": 403, "msg": "请从 App 内进入客服"})
		return
	}

	avator := ""
	userAgent := c.GetHeader("User-Agent")
	if tools.IsMobile(userAgent) {
		avator = "/static/images/1.png"
	} else {
		avator = "/static/images/2.png"
	}

	toId := c.PostForm("to_id")
	id := c.PostForm("visitor_id")

	if id == "" {
		id = tools.Uuid()
	}
	refer := c.PostForm("refer")
	name := "Guest"
	city := ""
	countryname, cityname := tools.GetCity("./config/GeoLite2-City.mmdb", c.ClientIP())
	if countryname != "" || cityname != "" {
		city = fmt.Sprintf("%s %s", countryname, cityname)
		name = fmt.Sprintf("%s Guest", city)
	}

	client_ip := c.ClientIP()
	extra := c.PostForm("extra")
	extraJson := tools.Base64Decode(extra)
	if extraJson != "" {
		var extraObj VisitorExtra
		err := json.Unmarshal([]byte(extraJson), &extraObj)
		if err == nil {
			if extraObj.VisitorName != "" {
				name = extraObj.VisitorName
			}
			if extraObj.VisitorAvatar != "" {
				avator = extraObj.VisitorAvatar
			}
		}
	}
	//log.Println(name,avator,c.ClientIP(),toId,id,refer,city,client_ip)
	if name == "" || avator == "" || toId == "" || id == "" || refer == "" || client_ip == "" {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "error",
		})
		return
	}
	visitor := models.FindVisitorByVistorId(id)
	if visitor.ID != 0 && visitor.ToId != "" {
		toId = visitor.ToId
	}
	kefuInfo := models.FindUser(toId)
	if kefuInfo.ID == 0 {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "The customer service account does not exist",
		})
		return
	}
	var saveErr error
	if visitor.ID != 0 {
		//更新状态上线，保留转接后的客服归属。
		saveErr = models.UpdateVisitor(name, visitor.Avator, id, 1, c.ClientIP(), c.ClientIP(), refer, extra)
		if saveErr == nil {
			visitor = models.FindVisitorByVistorId(id)
		}
	} else {
		visitor, saveErr = models.CreateVisitor(name, avator, c.ClientIP(), toId, id, refer, city, client_ip, extra)
	}
	if saveErr != nil || visitor.ID == 0 {
		c.JSON(200, gin.H{"code": 500, "msg": "登录保存失败"})
		return
	}

	//各种通知
	go SendNoticeEmail(kefuInfo.Name, visitor.Name, " incoming!")
	//go SendAppGetuiPush(kefuInfo.Name, visitor.Name, visitor.Name+" incoming!")
	go SendVisitorLoginNotice(visitor.Name, visitor.Avator, visitor.Name+" incoming!", visitor.VisitorId)
	go ws.VisitorOnline("", visitor)

	// 下发访客 token，后续取历史消息 / 未读数时用来证明「我就是这个访客」。
	visitorToken, err := tools.MakeToken(map[string]interface{}{
		"visitor_id":  visitor.VisitorId,
		"create_time": time.Now().Unix(),
	})
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "登录失败"})
		return
	}

	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "ok",
		"result": gin.H{
			"id":           visitor.ID,
			"name":         visitor.Name,
			"avator":       visitor.Avator,
			"visitor_id":   visitor.VisitorId,
			"to_id":        visitor.ToId,
			"client_ip":    visitor.ClientIp,
			"city":         visitor.City,
			"refer":        visitor.Refer,
			"created_at":   visitor.CreatedAt,
			"last_message": visitor.LastMessage,
			"token":        visitorToken,
		},
	})
}
func GetVisitor(c *gin.Context) {
	visitorId := c.Query("visitorId")
	visitor := models.FindVisitorByVistorId(visitorId)
	if common.AppChatEnabled() && (c.GetString("kefu_name") == "" || visitor.ID == 0) {
		c.JSON(403, gin.H{"code": 403, "msg": "无权访问该会话"})
		return
	}
	visitor.Name = visitor.DisplayName()
	c.JSON(200, gin.H{
		"code":   200,
		"msg":    "ok",
		"result": visitor,
	})
}

// @Summary 获取访客列表接口
// @Produce  json
// @Accept multipart/form-data
// @Param page query   string true "分页"
// @Param token header string true "认证token"
// @Success 200 {object} controller.Response
// @Failure 200 {object} controller.Response
// @Router /visitors [get]
func GetVisitors(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	pagesize, _ := strconv.Atoi(c.Query("pagesize"))
	if page < 1 {
		page = 1
	}
	if pagesize < 1 {
		pagesize = 10
	}
	if pagesize > 100 {
		pagesize = 100
	}
	visitors := models.FindVisitors(uint(page), uint(pagesize))
	for i := range visitors {
		visitors[i].Name = visitors[i].DisplayName()
	}
	count := models.CountVisitors()
	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "ok",
		"result": gin.H{
			"list":     visitors,
			"count":    count,
			"pagesize": pagesize,
		},
	})
}

// 客服共享会话，访客仍只能访问自己的会话。
func visitorScopeAllows(c *gin.Context, visitorID string) bool {
	if id, ok := c.Get("visitor_id"); ok {
		return visitorID != "" && id == visitorID
	}
	return c.GetString("kefu_name") != "" && models.FindVisitorByVistorId(visitorID).ID != 0
}

func GetVisitorMessageStatus(c *gin.Context) {
	visitorID := c.Query("visitor_id")
	if visitorID == "" {
		visitorID = c.Query("visitorId")
	}
	if visitorID == "" {
		c.JSON(200, gin.H{"code": 400, "msg": "visitor_id不能为空"})
		return
	}
	if !visitorScopeAllows(c, visitorID) {
		c.JSON(200, gin.H{"code": 403, "msg": "无权访问该会话"})
		return
	}
	unread, err := models.FindUnreadMessageNumByVisitorId(visitorID, incomingMessageType(c))
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "获取未读消息失败"})
		return
	}
	c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": gin.H{"unread": unread}})
}

func MarkVisitorMessageRead(c *gin.Context) {
	visitorID := c.PostForm("visitor_id")
	if visitorID == "" {
		visitorID = c.Query("visitor_id")
	}
	if visitorID == "" {
		visitorID = c.Query("visitorId")
	}
	if visitorID == "" {
		c.JSON(200, gin.H{"code": 400, "msg": "visitor_id不能为空"})
		return
	}
	if !visitorScopeAllows(c, visitorID) {
		c.JSON(200, gin.H{"code": 403, "msg": "无权访问该会话"})
		return
	}
	lastID, err := strconv.ParseUint(c.PostForm("last_message_id"), 10, 32)
	if err != nil || lastID == 0 {
		c.JSON(200, gin.H{"code": 400, "msg": "last_message_id必须是已展示的消息ID"})
		return
	}
	changed, err := models.ReadMessageByVisitorId(visitorID, incomingMessageType(c), uint(lastID))
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "更新已读消息失败"})
		return
	}
	if changed && c.GetString("kefu_name") != "" {
		ws.NotifyRead(c.GetString("kefu_name"))
	}
	c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": gin.H{"changed": changed}})
}

func incomingMessageType(c *gin.Context) string {
	if _, visitor := c.Get("visitor_id"); visitor {
		return "kefu"
	}
	return "visitor"
}

func GetKefuUnreadMessages(c *gin.Context) {
	rows, err := models.FindKefuUnreadMessages()
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "获取未读消息失败"})
		return
	}
	counts := make(map[string]uint, len(rows))
	var total uint
	var lastMessageID uint
	for _, row := range rows {
		counts[row.VisitorId] = row.Unread
		total += row.Unread
		if row.LastMessageID > lastMessageID {
			lastMessageID = row.LastMessageID
		}
	}
	c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": gin.H{"counts": counts, "total": total, "last_message_id": lastMessageID}})
}

func MarkKefuMessagesRead(c *gin.Context) {
	kefuName := c.GetString("kefu_name")
	if kefuName == "" {
		c.JSON(200, gin.H{"code": 403, "msg": "无权更新已读消息"})
		return
	}
	lastID, err := strconv.ParseUint(c.PostForm("last_message_id"), 10, 32)
	if err != nil || lastID == 0 {
		c.JSON(200, gin.H{"code": 400, "msg": "last_message_id必须是未读汇总的消息ID"})
		return
	}
	if err := models.ReadKefuMessages(uint(lastID)); err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "更新已读消息失败"})
		return
	}
	ws.NotifyRead(kefuName)
	c.JSON(200, gin.H{"code": 200, "msg": "ok"})
}

// @Summary 获取客服的在线访客列表接口
// @Produce  json
// @Success 200 {object} controller.Response
// @Failure 200 {object} controller.Response
// @Router /visitors_kefu_online [get]
func GetKefusVisitorOnlines(c *gin.Context) {
	users := make([]*VisitorOnline, 0)
	visitorIds := make([]string, 0)
	for _, visitor := range ws.ClientList.Snapshot() {
		if visitor == nil {
			continue
		}
		userInfo := new(VisitorOnline)
		userInfo.Uid = visitor.Id
		userInfo.Username = visitor.Name
		userInfo.Avator = visitor.Avator
		users = append(users, userInfo)
		visitorIds = append(visitorIds, visitor.Id)
	}

	//查询最新消息
	messages, err := models.FindLastMessage(visitorIds)
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "在线访客消息加载失败"})
		return
	}
	temp := make(map[string]string, 0)
	for _, mes := range messages {
		temp[mes.VisitorId] = mes.Content
	}
	for _, user := range users {
		user.LastMessage = temp[user.Uid]
		if user.LastMessage == "" {
			user.LastMessage = "new visitor"
		}
	}

	c.JSON(200, gin.H{
		"code":   200,
		"msg":    "ok",
		"result": users,
	})
}
