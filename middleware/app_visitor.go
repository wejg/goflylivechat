package middleware

import (
	"github.com/gin-gonic/gin"
	"goflylivechat/common"
	"goflylivechat/models"
	"goflylivechat/tools"
	"net/http"
)

func appAuthFailure(c *gin.Context, code int) {
	c.JSON(code, gin.H{"code": code, "msg": "客服会话无效或已过期，请重新进入"})
	c.Abort()
}
func AppSessionFailure(c *gin.Context, err error) {
	if err == models.ErrAppSession {
		appAuthFailure(c, 401)
		return
	}
	c.AbortWithStatusJSON(503, gin.H{"code": 503, "msg": "暂时无法验证客服会话，请稍后重试"})
}

func appVisitorIdentity(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !common.AppSameOrigin(c.Request) {
		appAuthFailure(c, 403)
		return false
	}
	s, err := models.CurrentAppVisitor(c.Request)
	if err != nil {
		AppSessionFailure(c, err)
		return false
	}
	// Check every alias/value: handlers historically read different parameter names.
	for _, key := range []string{"visitor_id", "visitorId"} {
		requested := append(c.QueryArray(key), c.PostFormArray(key)...)
		for _, id := range requested {
			if id != "" && id != s.VisitorID {
				appAuthFailure(c, 403)
				return false
			}
		}
	}
	c.Set("visitor_id", s.VisitorID)
	c.Set("app_session_hash", s.Hash)
	c.Set("app_platform", s.Platform)
	return true
}

// AppVisitor is for visitor-only routes. Legacy behavior is kept only in disabled mode.
func AppVisitor(c *gin.Context) {
	if !common.AppChatEnabled() {
		c.Next()
		return
	}
	if appVisitorIdentity(c) {
		c.Next()
	}
}

// ChatActor also permits genuine agent JWTs for shared resources.
func ChatActor(c *gin.Context) {
	if !common.AppChatEnabled() {
		c.Next()
		return
	}
	// Explicit agent requests win; embedded visitor uploads must not inherit an admin cookie.
	if c.GetHeader("token") != "" && agentIdentity(c) {
		c.Next()
		return
	}
	if _, err := c.Request.Cookie(common.AppVisitorCookie); err == nil {
		if appVisitorIdentity(c) {
			c.Next()
		}
		return
	}
	if agentIdentity(c) {
		c.Next()
		return
	}
	if appVisitorIdentity(c) {
		c.Next()
	}
}

// AttachmentActor permits the union of independently proven identities for read-only assets.
func AttachmentActor(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.AbortWithStatus(http.StatusMethodNotAllowed)
		return
	}
	if !common.AppChatEnabled() {
		c.Next()
		return
	}
	visitorOK := false
	session, err := models.CurrentAppVisitor(c.Request)
	if err == nil {
		c.Set("visitor_id", session.VisitorID)
		c.Set("app_session_hash", session.Hash)
		visitorOK = true
	}
	agentOK := agentIdentity(c)
	if !visitorOK && !agentOK {
		AppSessionFailure(c, err)
		return
	}
	c.Next()
}

func agentIdentity(c *gin.Context) bool {
	token := c.GetHeader("token")
	if token == "" {
		if cookie, err := c.Request.Cookie("gofly_agent"); err == nil {
			if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && !common.AppSameOrigin(c.Request) {
				return false
			}
			token = cookie.Value
		}
	}
	code, _ := setAgent(c, tools.ParseToken(token))
	return code == 200
}
