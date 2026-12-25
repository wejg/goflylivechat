package controller

import (
	"github.com/gin-gonic/gin"
	"goflylivechat/common"
	"goflylivechat/middleware"
	"goflylivechat/models"
	"goflylivechat/tools"
	"net/http"
	"os"
	"time"
)

const agentCookieName = "gofly_agent"

func setAgentCookie(c *gin.Context, token string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: agentCookieName, Value: token, Path: "/", MaxAge: age, Secure: os.Getenv("GOFLY_ENV") != "development", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	c.Header("Cache-Control", "private, no-store")
}

func issueAgentSession(c *gin.Context, agent models.User) {
	issued := time.Now()
	now := issued.Unix()
	expires := now + middleware.AgentSessionSeconds
	sid := c.GetString("agent_session")
	loginAt := c.GetInt64("agent_login_at")
	if sid == "" {
		loginAt = issued.UnixMicro()
		// A second password login in this browser shares its existing pages.
		if cookie, err := c.Request.Cookie(agentCookieName); err == nil {
			claims := tools.ParseToken(cookie.Value)
			if claims["kefu_id"] == float64(agent.ID) && claims["kefu_name"] == agent.Name {
				sid, _ = claims["sid"].(string)
			}
		}
		if sid == "" {
			sid = tools.Uuid()
		}
	}
	token, err := tools.MakeToken(map[string]interface{}{
		"kefu_name": agent.Name, "kefu_id": agent.ID, "create_time": now, "exp": expires, "sid": sid, "login_at": loginAt,
	})
	if err != nil {
		c.JSON(200, gin.H{"code": 500, "message": "Login temporarily unavailable"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	if !common.AppChatEnabled() || common.AppSameOrigin(c.Request) {
		setAgentCookie(c, token, middleware.AgentSessionSeconds)
	}
	c.JSON(200, gin.H{"code": 200, "message": "Login successful", "result": gin.H{"token": token, "created_at": now, "expires_at": expires}})
}

func SetAgentSession(c *gin.Context) {
	if common.AppChatEnabled() && !common.AppSameOrigin(c.Request) {
		c.AbortWithStatus(403)
		return
	}
	if c.GetHeader("token") == "" {
		c.AbortWithStatus(401)
		return
	}
	issueAgentSession(c, middleware.CurrentAgent(c))
}
func DeleteAgentSession(c *gin.Context) {
	if !common.AppSameOrigin(c.Request) {
		c.AbortWithStatus(403)
		return
	}
	setAgentCookie(c, "", -1)
	c.JSON(200, gin.H{"code": 200})
}
