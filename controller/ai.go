package controller

import (
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"goflylivechat/internal/assistant"
	"goflylivechat/models"
	"goflylivechat/ws"
)

var aiSettingsMu sync.Mutex

func AISettings(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if c.Request.Method == "POST" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
		if err := c.Request.ParseMultipartForm(2 << 20); err != nil {
			c.JSON(200, gin.H{"code": 400, "msg": "文件或表单过大（限 2 MB）"})
			return
		}
		var md string
		file, h, err := c.Request.FormFile("knowledge")
		if err == nil {
			defer file.Close()
			data, e := io.ReadAll(file)
			if e != nil || len(data) == 0 || !strings.HasSuffix(strings.ToLower(h.Filename), ".md") {
				c.JSON(200, gin.H{"code": 400, "msg": "请上传非空 Markdown (.md) 文件"})
				return
			}
			md = string(data)
		} else if err != http.ErrMissingFile {
			c.JSON(200, gin.H{"code": 400, "msg": "无法读取文件"})
			return
		}
		cfg := assistant.Config{Base: strings.TrimRight(strings.TrimSpace(c.PostForm("base")), "/"), Key: strings.TrimSpace(c.PostForm("key")), Model: strings.TrimSpace(c.PostForm("model")), Enabled: c.PostForm("enabled") == "true", Images: c.PostForm("images") == "true"}
		if len(cfg.Base) > 512 || len(cfg.Key) > 4096 || len(cfg.Model) > 128 || strings.ContainsAny(cfg.Key, "\r\n") {
			c.JSON(200, gin.H{"code": 400, "msg": "接口参数无效"})
			return
		}
		aiSettingsMu.Lock()
		defer aiSettingsMu.Unlock()
		wasEnabled := models.AIEnabled()
		if err := models.SaveAI(cfg, md); err != nil {
			c.JSON(200, gin.H{"code": 400, "msg": err.Error()})
			return
		}
		if wasEnabled != cfg.Enabled {
			ws.NotifyAIEnabled(cfg.Enabled)
		}
	}
	cfg := models.AI()
	if cfg == nil {
		cfg = &assistant.Config{}
	}
	c.JSON(200, gin.H{"code": 200, "result": cfg, "has_key": cfg.Key != ""})
}

func AIStates(c *gin.Context) {
	states := map[string]models.AIState{}
	var rows []models.Visitor
	if models.DB.Select("visitor_id,ai_mode,ai_reason,ai_until").Where("ai_mode <> ''").Find(&rows).Error != nil {
		c.JSON(500, gin.H{"code": 500})
		return
	}
	for _, v := range rows {
		if s := v.AIState(); s.Mode != "" {
			states[v.VisitorId] = s
		}
	}
	c.JSON(200, gin.H{"code": 200, "result": states})
}

func ManualReception(c *gin.Context) {
	id := c.PostForm("visitor_id")
	on := c.PostForm("manual")
	if id == "" || (on != "true" && on != "false") {
		c.JSON(200, gin.H{"code": 400, "msg": "会话或开关参数无效"})
		return
	}
	if err := models.SetManual(id, on == "true"); err != nil {
		c.JSON(200, gin.H{"code": 500, "msg": "切换人工接待失败，请重试"})
		return
	}
	ws.PublishAIState(id)
	c.JSON(200, gin.H{"code": 200})
}
