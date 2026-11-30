package handler

import (
	"context"
	"errors"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
)

func zhixunSharedPickerAllowed(ctx context.Context, agent *types.CustomAgent) bool {
	if agent == nil {
		return true
	}
	platform, err := zhixun.PlatformSource(ctx, agent.TenantID)
	return err == nil && !platform
}

func zhixunListSharedAgentPicker(ctx context.Context, existing []*types.SharedAgentInfo) ([]*types.SharedAgentInfo, error) {
	agents := zhixun.PlatformAgentsFromContext(ctx)
	if _, ok := zhixun.BrowserCaller(ctx); !agents.Enabled() || !ok {
		return existing, nil
	}
	catalog, err := agents.Catalog(ctx, false)
	if err != nil {
		return nil, apperrors.NewInternalServerError("暂时无法读取平台智能体")
	}
	for _, entry := range catalog {
		if !entry.Authorized || entry.SourceTenantID == types.CallerFromContext(ctx).TenantID {
			continue
		}
		existing = append(existing, &types.SharedAgentInfo{
			SourceTenantID: entry.SourceTenantID,
			Permission:     types.OrgRoleViewer,
			OrgName:        "智询平台",
			ShareID:        "zx:" + entry.ID,
			Agent: &types.CustomAgent{
				ID: entry.ID, TenantID: entry.SourceTenantID, Name: entry.Name,
				Description: entry.Description, Avatar: entry.Avatar,
				Config: types.CustomAgentConfig{AgentMode: entry.AgentMode, KBSelectionMode: "none", MCPSelectionMode: "none", SkillsSelectionMode: "none"},
			},
		})
	}
	return existing, nil
}

func zhixunSharedAgentPickerResult(ctx context.Context, service interfaces.AgentShareService, tenant uint64, role types.TenantRole) ([]*types.SharedAgentInfo, error) {
	list, err := service.ListSharedAgents(ctx, tenant, role)
	if err != nil {
		return nil, err
	}
	return zhixunListSharedAgentPicker(ctx, list)
}

func zhixunSuggestionForbidden(err error) bool {
	var appError *apperrors.AppError
	return zhixun.PolicyEnabled() && errors.As(err, &appError) && appError.HTTPCode == http.StatusForbidden
}

func zhixunAuthConfig(c *gin.Context, body gin.H) gin.H {
	if zhixun.PlatformAgentsFromContext(c.Request.Context()).Enabled() {
		body["zhixun_platform_agents"] = true
	}
	return body
}
