package session

import (
	"context"
	"net/http"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
)

func zhixunSelectedAgentDenied(ctx context.Context, agent *types.CustomAgent, id string, source uint64) bool {
	if agent != nil {
		return false
	}
	return source != 0 || zhixun.CheckPlatformQA(ctx, id, source) != nil
}

func zhixunQAExecution(ctx context.Context, agent *types.CustomAgent) context.Context {
	return zhixun.WithQAAgent(ctx, agent)
}

func zhixunInteractiveSandboxDenied(c *gin.Context, sessionID string) bool {
	if zhixun.CheckInteractiveSandbox(c.Request.Context(), sessionID, c.Query("agent_id")) == nil {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "平台智能体仅支持问答"})
	return true
}

func zhixunLocalQAAllowed(ctx context.Context, agentID string) bool {
	if types.IsBuiltinAgentID(agentID) {
		return true
	}
	platform, err := zhixun.PlatformSource(ctx, types.CallerFromContext(ctx).TenantID)
	return err == nil && (!platform || zhixun.PlatformAdmin(ctx))
}
