package router

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func platformAgentsFromService(service interfaces.AgentShareService) *zhixun.PlatformAgents {
	provider, _ := service.(interface{ ZhixunPlatformAgents() *zhixun.PlatformAgents })
	if provider == nil {
		return nil
	}
	return provider.ZhixunPlatformAgents()
}

func zhixunPlatformAgentsContext(service interfaces.AgentShareService) gin.HandlerFunc {
	agents := platformAgentsFromService(service)
	return func(c *gin.Context) {
		if agents.Enabled() {
			c.Request = c.Request.WithContext(zhixun.WithPlatformAgents(c.Request.Context(), agents))
		}
	}
}

func zhixunAgentReply(c *gin.Context, data any, err error) {
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
		return
	}
	status, message := http.StatusInternalServerError, "暂时无法处理智能体权限"
	switch {
	case errors.Is(err, zhixun.ErrPlatformAgentUnavailable):
		status, message = http.StatusNotFound, "平台智能体或申请不可用"
	case errors.Is(err, zhixun.ErrPlatformAgentForbidden):
		status, message = http.StatusForbidden, "没有操作权限"
	case errors.Is(err, zhixun.ErrPlatformAgentConflict):
		status, message = http.StatusConflict, "授权或申请状态已变更，请刷新后重试"
	}
	c.JSON(status, gin.H{"success": false, "message": message})
}

func zhixunInvalidAgentInput(c *gin.Context) {
	c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数无效"})
}

func registerZhixunPlatformAgentRoutes(r *gin.RouterGroup, service interfaces.AgentShareService) {
	agents := platformAgentsFromService(service)
	if !agents.Enabled() {
		return
	}
	group := r.Group("/zhixun", func(c *gin.Context) {
		if _, ok := zhixun.BrowserCaller(c.Request.Context()); !ok {
			zhixunAgentReply(c, nil, zhixun.ErrPlatformAgentForbidden)
			c.Abort()
		}
	})
	group.GET("/platform-agents", func(c *gin.Context) {
		list, err := agents.Catalog(c.Request.Context(), false)
		zhixunAgentReply(c, list, err)
	})
	group.POST("/platform-agents/:id/access-requests", func(c *gin.Context) {
		var input struct {
			Reason string `json:"reason" binding:"max=1000"`
		}
		if c.ShouldBindJSON(&input) != nil {
			zhixunInvalidAgentInput(c)
			return
		}
		id, err := agents.RequestAccess(c.Request.Context(), c.Param("id"), strings.TrimSpace(input.Reason))
		zhixunAgentReply(c, gin.H{"id": id}, err)
	})
	group.GET("/me/agent-access-requests", zhixunRequestList(agents, false))
	admin := group.Group("/admin", func(c *gin.Context) {
		if !types.IsSystemAdminFromContext(c.Request.Context()) {
			zhixunAgentReply(c, nil, zhixun.ErrPlatformAgentForbidden)
			c.Abort()
		}
	})
	admin.GET("/agent-access-requests", zhixunRequestList(agents, true))
	admin.PUT("/agent-access-requests/:id/review", func(c *gin.Context) {
		var input struct {
			Status string `json:"status" binding:"required,oneof=approved rejected"`
			Note   string `json:"note" binding:"max=1000"`
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil || c.ShouldBindJSON(&input) != nil {
			zhixunInvalidAgentInput(c)
			return
		}
		zhixunAgentReply(c, nil, agents.Review(c.Request.Context(), id.String(), input.Status, strings.TrimSpace(input.Note)))
	})
	admin.DELETE("/agent-access-requests/:id/grant", func(c *gin.Context) {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			zhixunInvalidAgentInput(c)
			return
		}
		zhixunAgentReply(c, nil, agents.Revoke(c.Request.Context(), id.String()))
	})
	admin.GET("/platform-agents", func(c *gin.Context) {
		list, err := agents.Catalog(c.Request.Context(), true)
		zhixunAgentReply(c, list, err)
	})
	admin.PUT("/platform-agents/:id/publication", func(c *gin.Context) {
		var input struct {
			Published *bool `json:"published" binding:"required"`
		}
		if c.ShouldBindJSON(&input) != nil {
			zhixunInvalidAgentInput(c)
			return
		}
		zhixunAgentReply(c, nil, agents.Publish(c.Request.Context(), c.Param("id"), *input.Published))
	})
	admin.GET("/platform-agents/:id/role-grants", func(c *gin.Context) {
		list, err := agents.RoleGrants(c.Request.Context(), c.Param("id"))
		zhixunAgentReply(c, list, err)
	})
	admin.PUT("/platform-agents/:id/role-grants", func(c *gin.Context) {
		var input struct {
			RoleKey string `json:"role_key" binding:"required,max=255"`
			Granted *bool  `json:"granted" binding:"required"`
		}
		if c.ShouldBindJSON(&input) != nil || strings.TrimSpace(input.RoleKey) == "" {
			zhixunInvalidAgentInput(c)
			return
		}
		zhixunAgentReply(c, nil, agents.ChangeRoleGrant(c.Request.Context(), c.Param("id"), strings.TrimSpace(input.RoleKey), *input.Granted))
	})
}

func zhixunRequestList(agents *zhixun.PlatformAgents, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "50"))
		offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
		if limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 {
			zhixunInvalidAgentInput(c)
			return
		}
		list, err := agents.Requests(c.Request.Context(), admin, limit, offset)
		zhixunAgentReply(c, list, err)
	}
}

// The platform workspace contains drafts and source configuration. Only a
// human system administrator may act as a member of that workspace.
func zhixunPlatformWorkspaceGuard(c *gin.Context) {
	ctx := c.Request.Context()
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || zhixun.PlatformAdmin(ctx) || strings.HasPrefix(c.FullPath(), "/api/v1/auth/") {
		return
	}
	platform, err := zhixun.PlatformSource(ctx, caller.TenantID)
	if platform || err != nil {
		zhixunAgentReply(c, nil, zhixun.ErrPlatformAgentForbidden)
		c.Abort()
	}
}
