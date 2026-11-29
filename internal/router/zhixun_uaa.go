package router

import (
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
)

func registerZhixunLogin(r *gin.RouterGroup, h *handler.AuthHandler) {
	if zhixun.UAAEnabled() {
		r.POST("/auth/login", middleware.PublicAuthRateLimit(), h.Login)
		return
	}
	r.POST("/auth/login", h.Login)
}
