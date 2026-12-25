package middleware

import (
	"github.com/gin-gonic/gin"
	"goflylivechat/models"
	"goflylivechat/tools"
	"strconv"
	"time"
)

const AgentSessionSeconds = 30 * 24 * 60 * 60

func requestClaims(c *gin.Context) map[string]interface{} {
	token := c.GetHeader("token")
	if token == "" {
		token = c.Query("token")
	}
	return tools.ParseToken(token)
}

func JwtApiMiddleware(c *gin.Context) {
	requireAgent(c, requestClaims(c))
}

func requireAgent(c *gin.Context, claims map[string]interface{}) {
	if code, msg := setAgent(c, claims); code != 200 {
		c.AbortWithStatusJSON(200, gin.H{"code": code, "msg": msg})
	}
}

// Cookie and token entry points share account and lifetime checks.
func setAgent(c *gin.Context, claims map[string]interface{}) (int, string) {
	name, _ := claims["kefu_name"].(string)
	id, hasID := claims["kefu_id"].(float64)
	created, valid := claims["create_time"].(float64)
	if !valid || !hasID || name == "" {
		return 400, "验证失败"
	}
	now := time.Now().Unix()
	// Legacy tokens have no exp. Keep their original limit so expired logins cannot return.
	expires := int64(created) + 24*60*60
	if exp, ok := claims["exp"].(float64); ok {
		expires = int64(exp)
	}
	if int64(created) > now+60 || now >= expires || expires > int64(created)+AgentSessionSeconds {
		return 401, "token失效"
	}
	var agent models.User
	if models.DB == nil || models.DB.Select("id,name,nickname,avator").Where("id=? AND name=?", id, name).First(&agent).Error != nil {
		return 401, "客服账号不可用"
	}
	c.Set("kefu_id", id)
	c.Set("kefu_name", agent.Name)
	c.Set("agent", agent)
	c.Set("agent_expires_at", expires)
	sid, _ := claims["sid"].(string)
	if sid == "" {
		// Existing logins predate session IDs. Preserve their identity across renewal.
		sid = "legacy-" + strconv.FormatInt(int64(created), 10)
	}
	loginAt, _ := claims["login_at"].(float64)
	if loginAt == 0 {
		loginAt = created * 1e6
	}
	c.Set("agent_login_at", int64(loginAt))
	c.Set("agent_session", sid)
	return 200, "ok"
}

func CurrentAgent(c *gin.Context) models.User {
	value, _ := c.Get("agent")
	agent, _ := value.(models.User)
	return agent
}
