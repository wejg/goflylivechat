package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"goflylivechat/common"
	"goflylivechat/middleware"
	"goflylivechat/models"
	"goflylivechat/tools"
	"goflylivechat/ws"
	"mime/multipart"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
)

func messageIdempotencyKey(c *gin.Context) string {
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if key == "" {
		key = strings.TrimSpace(c.PostForm("client_message_id"))
	}
	if len([]rune(key)) > 100 || strings.HasPrefix(strings.ToLower(key), models.FAQReplyKeyPrefix) {
		return ""
	}
	return key
}

// Check retries before throttling, including when the first HTTP response was lost.
func messageRetry(c *gin.Context, key, agent, visitor, kind string, faq bool) (found, handled bool) {
	existing, found, err := models.FindMessageByClientID(key)
	switch {
	case err != nil:
		c.JSON(200, gin.H{"code": 500, "msg": "消息查询失败，请重试"})
	case !found:
		return false, false
	case !existing.Matches(agent, visitor, kind):
		c.JSON(200, gin.H{"code": 409, "msg": "消息幂等键已被其他会话使用"})
	case faq:
		return true, false
	default:
		c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": gin.H{"message_id": existing.ID}})
	}
	return found, true
}

func messageSaveFailed(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, models.ErrFAQPaused):
		c.JSON(200, gin.H{"code": 409, "msg": "当前由人工处理，请直接发送消息"})
	case errors.Is(err, models.ErrFAQMessageConflict), errors.Is(err, models.ErrMessageConflict):
		c.JSON(200, gin.H{"code": 409, "msg": "消息已变化，请刷新后重试"})
	default:
		c.JSON(200, gin.H{"code": 500, "msg": "消息保存失败，请重试"})
	}
	return true
}

func SendMessageV2(c *gin.Context) {
	fromId := c.PostForm("from_id")
	if common.AppChatEnabled() {
		id, _ := c.Get("visitor_id")
		trusted, ok := id.(string)
		if !ok || trusted == "" || (fromId != "" && fromId != trusted) {
			c.JSON(403, gin.H{"code": 403, "msg": "无权使用该访客身份"})
			return
		}
		fromId = trusted
	}
	if !common.AppChatEnabled() && models.AIEnabled() && (fromId == "" || tools.ParseToken(c.GetHeader("token"))["visitor_id"] != fromId) {
		c.JSON(403, gin.H{"code": 403, "msg": "请刷新客服页面后重试"})
		return
	}
	toId := c.PostForm("to_id")
	content := c.PostForm("content")
	cType := c.PostForm("type")
	clientMessageID := messageIdempotencyKey(c)
	var faqAnswer string
	if faqID := c.PostForm("faq_id"); faqID != "" {
		content, faqAnswer = common.SupportFAQ(faqID, c.GetString("app_platform"))
		if !common.AppChatEnabled() || faqAnswer == "" || clientMessageID == "" {
			c.JSON(200, gin.H{"code": 400, "msg": "常见问题无效，请刷新后重试"})
			return
		}
	}
	if content == "" || len([]rune(content)) > 2048 {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "内容不能为空或超过 2048 个字符",
		})
		return
	}
	if cType == "kefu" {
		c.JSON(200, gin.H{"code": 403, "msg": "客服消息请使用已认证接口"})
		return
	}
	if cType != "visitor" {
		c.JSON(200, gin.H{"code": 400, "msg": "消息类型无效"})
		return
	}
	visitorInfo, kefuInfo, lookupErr := models.FindMessageParticipants(fromId, toId)

	if lookupErr != nil || kefuInfo.ID == 0 || visitorInfo.ID == 0 || visitorInfo.ToId != kefuInfo.Name {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "用户不存在",
		})
		return
	}

	if err := checkMessageUploads(content, visitorInfo.VisitorId); err != nil {
		c.JSON(403, gin.H{"code": 403, "msg": err.Error()})
		return
	}
	found, handled := messageRetry(c, clientMessageID, kefuInfo.Name, visitorInfo.VisitorId, cType, faqAnswer != "")
	if handled {
		return
	}
	rateKey, rateLimit := "sendmessage:"+visitorInfo.VisitorId, uint(1)
	if faqAnswer != "" {
		rateKey, rateLimit = "sendfaq:"+visitorInfo.VisitorId, 3
	}
	if !found && (!tools.LimitFreqSingle(rateKey, rateLimit, 2) || !tools.LimitFreqSingle("send-ip:"+c.ClientIP(), 60, 2)) {
		c.JSON(200, gin.H{"code": 400, "msg": "发送频率过快，请稍后再试"})
		return
	}
	var messageID uint
	var faqReply models.Message
	var created bool
	var err error
	if faqAnswer == "" {
		messageID, created, err = models.SaveMessage(kefuInfo.Name, visitorInfo.VisitorId, content, cType, clientMessageID)
	} else {
		messageID, faqReply, created, err = models.CreateFAQExchange(kefuInfo.Name, visitorInfo.VisitorId, content, faqAnswer, clientMessageID)
	}
	if messageSaveFailed(c, err) {
		return
	}
	if created {
		guest, ok := ws.ClientList.Get(visitorInfo.VisitorId)
		if ok && guest != nil {
			guest.Touch()
		}
		msg := ws.TypeMessage{
			Type: "message",
			Data: ws.ClientMessage{
				MessageId: messageID,
				Avator:    visitorInfo.Avator,
				Id:        visitorInfo.VisitorId,
				Name:      visitorInfo.DisplayName(),
				ToId:      kefuInfo.Name,
				Content:   content,
				Time:      time.Now().UTC().Format(time.RFC3339),
				IsKefu:    "no",
			},
		}
		str, _ := json.Marshal(msg)
		ws.BroadcastKefu(str, "")
		if !ws.TeamOnline() {
			go SendNoticeEmail(kefuInfo.Name, content+"|"+visitorInfo.Name, content)
		}
		if faqReply.ID == 0 {
			if cfg := models.AI(); cfg != nil && cfg.Enabled {
				go ws.AIReply(visitorInfo, kefuInfo, messageID, cfg)
			} else {
				go ws.VisitorAutoReply(visitorInfo, kefuInfo, content, messageID)
			}
		} else {
			ws.KefuMessage(visitorInfo.VisitorId, faqReply.Content, kefuInfo, faqReply.ID, "")
			if cfg := models.AI(); cfg != nil && cfg.Enabled && visitorInfo.AIState().Mode != "human" {
				ws.ScheduleRisk(visitorInfo.VisitorId, cfg)
			}
		}
	}
	result := gin.H{"message_id": messageID}
	if faqReply.ID != 0 {
		result["auto_reply"] = ws.ClientMessage{
			MessageId: faqReply.ID, Content: faqReply.Content, Time: faqReply.CreatedAt.UTC().Format(time.RFC3339Nano), AutoReplyType: faqReply.AutoReplyType,
		}
	}
	c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": result})
}

func SendKefuMessage(c *gin.Context) {
	toId := c.PostForm("to_id")
	content := c.PostForm("content")
	clientMessageID := messageIdempotencyKey(c)
	if content == "" || len([]rune(content)) > 2048 {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "内容不能为空或超过 2048 个字符",
		})
		return
	}
	kefuInfo := middleware.CurrentAgent(c)
	visitorInfo := models.FindVisitorByVistorId(toId)

	if kefuInfo.ID == 0 || visitorInfo.ID == 0 {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "用户不存在",
		})
		return
	}

	if err := checkMessageUploads(content, visitorInfo.VisitorId); err != nil {
		c.JSON(403, gin.H{"code": 403, "msg": err.Error()})
		return
	}
	if _, handled := messageRetry(c, clientMessageID, kefuInfo.Name, visitorInfo.VisitorId, "kefu", false); handled {
		return
	}
	if !tools.LimitFreqSingle("agent-message:"+kefuInfo.Name, 5, 2) {
		c.JSON(200, gin.H{"code": 400, "msg": "发送频率过快，请稍后重试"})
		return
	}
	messageID, created, err := models.SaveMessage(kefuInfo.Name, visitorInfo.VisitorId, content, "kefu", clientMessageID)
	if messageSaveFailed(c, err) {
		return
	}
	if created {
		if models.AIEnabled() || visitorInfo.AIMode != "" {
			ws.PublishAIState(visitorInfo.VisitorId)
		}
		ws.VisitorMessage(visitorInfo.VisitorId, content, kefuInfo, messageID)
		ws.KefuMessage(visitorInfo.VisitorId, content, kefuInfo, messageID, clientMessageID)
	}
	c.JSON(200, gin.H{
		"code":   200,
		"msg":    "ok",
		"result": gin.H{"message_id": messageID},
	})

}
func SendVisitorNotice(c *gin.Context) {
	notice := c.Query("msg")
	if notice == "" {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "msg不能为空",
		})
		return
	}
	// 只广播给调用者自己的访客，避免一个客服向全站访客推送。
	kefuName, _ := c.Get("kefu_name")
	msg := ws.TypeMessage{
		Type: "notice",
		Data: notice,
	}
	for _, visitor := range ws.ClientList.Snapshot() {
		if visitor.RouteTo() != kefuName {
			continue
		}
		_ = ws.WriteJSON(visitor, msg)
	}
	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "ok",
	})
}
func SendCloseMessageV2(c *gin.Context) {
	visitorId := c.Query("visitor_id")
	if visitorId == "" {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "visitor_id不能为空",
		})
		return
	}

	kefuName, _ := c.Get("kefu_name")
	oldUser, ok := ws.ClientList.Get(visitorId)
	if oldUser != nil && ok {
		// 只能关闭分配给自己的访客会话。
		if oldUser.RouteTo() != kefuName {
			c.JSON(200, gin.H{"code": 403, "msg": "无权操作该访客"})
			return
		}
		err := oldUser.CloseWith("force_close")
		tools.Logger().Println("close_message", visitorId, err)
	}
	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "ok",
	})
}
func UploadImg(c *gin.Context) {
	f, err := c.FormFile("imgfile")
	if err != nil {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "上传失败!",
		})
		return
	}
	filepath, _, ok := saveUpload(c, f, allowedImageExts, maxImageSize, "上传失败!图片不允许超过 10M")
	if !ok {
		return
	}
	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "上传成功!",
		"result": gin.H{
			"path": filepath,
		},
	})
}

// 允许上传的附件类型。白名单而非黑名单：
// 上传目录通过 /static 直接对外，一旦能传 .html/.svg 就等于在本站域名下托管脚本。
var allowedFileExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".pdf": true, ".txt": true, ".csv": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".zip": true, ".rar": true, ".7z": true,
	".mp3": true, ".mp4": true,
}

var allowedImageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
}

const (
	maxImageSize = 10 * 1024 * 1024
	maxFileSize  = 20 * 1024 * 1024
)

// saveUpload 承载两个上传接口的公共逻辑：类型校验、大小校验、落盘。
func saveUpload(c *gin.Context, f *multipart.FileHeader, allowed map[string]bool, maxSize int64, tip string) (string, string, bool) {
	fileExt := strings.ToLower(path.Ext(f.Filename))
	if f.Size > maxSize {
		c.JSON(200, gin.H{"code": 400, "msg": tip})
		return "", "", false
	}
	if !allowed[fileExt] {
		c.JSON(200, gin.H{"code": 400, "msg": "上传失败!不支持的文件类型"})
		return "", "", false
	}
	fildDir := fmt.Sprintf("%s%d%s/", common.Upload, time.Now().Year(), time.Now().Month().String())
	if err := os.MkdirAll(fildDir, 0o755); err != nil {
		c.JSON(500, gin.H{"code": 500, "msg": "上传失败!"})
		return "", "", false
	}
	fileName := tools.Md5(fmt.Sprintf("%s%s", f.Filename, time.Now().String()))
	filepath := fmt.Sprintf("%s%s%s", fildDir, fileName, fileExt)
	if err := c.SaveUploadedFile(f, filepath); err != nil {
		c.JSON(500, gin.H{"code": 500, "msg": "上传失败!"})
		return "", "", false
	}
	publicPath, ok := privateUploadPath(c, filepath, f.Filename)
	if !ok {
		_ = os.Remove(filepath)
		return "", "", false
	}
	return publicPath, fileExt, true
}

func UploadFile(c *gin.Context) {
	f, err := c.FormFile("realfile")
	if err != nil {
		c.JSON(200, gin.H{
			"code": 400,
			"msg":  "上传失败!",
		})
		return
	}
	filepath, fileExt, ok := saveUpload(c, f, allowedFileExts, maxFileSize, "上传失败!不允许超过20M")
	if !ok {
		return
	}
	c.JSON(200, gin.H{
		"code": 200,
		"msg":  "上传成功!",
		"result": gin.H{
			"path": filepath,
			"ext":  fileExt,
			"size": f.Size,
			"name": f.Filename,
		},
	})
}
func GetMessagespages(c *gin.Context) {
	visitorId := c.Query("visitor_id")
	if !visitorScopeAllows(c, visitorId) {
		c.JSON(200, gin.H{"code": 403, "msg": "无权访问该会话"})
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pagesize", "10"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 10
	}
	if pageSize > 20 {
		pageSize = 20
	}
	queryPage := page
	var cursor uint
	_, before := c.Request.URL.Query()["before_id"]
	_, after := c.Request.URL.Query()["after_id"]
	if before && after {
		c.JSON(200, gin.H{"code": 400, "msg": "不能同时指定前后游标"})
		return
	}
	if before || after {
		key := "before_id"
		if after {
			key = "after_id"
		}
		id, err := strconv.ParseUint(c.Query(key), 10, 32)
		if err != nil || id == 0 {
			c.JSON(200, gin.H{"code": 400, "msg": key + "必须是正整数消息ID"})
			return
		}
		cursor = uint(id)
		queryPage = 1
	}
	list, err := models.FindMessageByPage(visitorId, uint(queryPage), uint(pageSize), after, cursor)
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "聊天记录加载失败，请重试"})
		return
	}
	agent := c.GetString("kefu_name")
	for _, item := range list {
		if agent == "" && item.AutoReplyType == "ai" {
			item.AutoReplyType = ""
		}
		ownReply := agent != "" && item.MesType == "kefu" && item.KefuId == agent
		ownQuestion := item.MesType == "visitor" && c.GetString("visitor_id") == item.VisitorId
		if !ownReply && !ownQuestion {
			item.ClientMessageID = nil
		}
	}
	result := gin.H{"page": page, "list": list, "pagesize": pageSize}
	if c.Query("skip_count") != "1" {
		result["count"] = models.CountMessage("visitor_id = ?", visitorId)
	}
	c.JSON(200, gin.H{"code": 200, "msg": "ok", "result": result})
}
