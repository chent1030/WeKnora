package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type agentCreationService struct{ interfaces.CustomAgentService }

func (agentCreationService) GetAgentByID(context.Context, string) (*types.CustomAgent, error) {
	return &types.CustomAgent{ID: "existing"}, nil
}

func (agentCreationService) CreateAgent(_ context.Context, agent *types.CustomAgent) (*types.CustomAgent, error) {
	return agent, nil
}

func (agentCreationService) CopyAgent(context.Context, string) (*types.CustomAgent, error) {
	return &types.CustomAgent{ID: "copied"}, nil
}

func TestAgentCreationAndCopyRequireSystemAdmin(t *testing.T) {
	for _, tc := range []struct {
		name        string
		role        types.TenantRole
		systemAdmin bool
		want        int
	}{
		{"member", types.TenantRoleContributor, false, http.StatusForbidden},
		{"tenant admin", types.TenantRoleAdmin, false, http.StatusForbidden},
		{"system admin", types.TenantRoleViewer, true, http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
				ctx := types.WithCaller(c.Request.Context(), types.Caller{UserID: "user", TenantID: 2, Role: tc.role})
				ctx = context.WithValue(ctx, types.SystemAdminContextKey, tc.systemAdmin)
				c.Request = c.Request.WithContext(ctx)
			})
			h := handler.NewCustomAgentHandler(agentCreationService{}, nil, nil, nil, nil, service.HostSandboxManager{}, nil, nil, nil)
			RegisterCustomAgentRoutes(r.Group("/api/v1"), h, &rbacGuards{})
			for _, path := range []string{"/api/v1/agents", "/api/v1/agents/existing/copy"} {
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"Sample","config":{}}`))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				require.Equal(t, tc.want, w.Code, "%s: %s", path, w.Body.String())
			}
		})
	}
}
