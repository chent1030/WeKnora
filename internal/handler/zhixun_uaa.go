package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
)

func bindZhixunLogin(c *gin.Context, req *types.LoginRequest) error {
	if !zhixun.UAAEnabled() {
		return c.ShouldBindJSON(req)
	}
	// The legacy JSON key carries the UAA login identifier, which can
	// be a username or email depending on the UAA tenant's login policy.
	var credentials struct {
		Login    string `json:"email" binding:"required,max=320"`
		Password string `json:"password" binding:"required,max=1024"`
	}
	if err := c.ShouldBindJSON(&credentials); err != nil {
		return err
	}
	req.Email, req.Password = credentials.Login, credentials.Password
	return nil
}

func (h *AuthHandler) ZhixunOIDCConfig(c *gin.Context) {
	if !zhixun.UAAEnabled() {
		h.GetOIDCConfig(c)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true, "enabled": true, "login_text": zhixun.UAALoginText(),
		"provider_display_name": zhixun.UAAEnv("PROJECT_NAME"),
	})
}
