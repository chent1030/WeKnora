package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type phase4RouteService struct {
	interfaces.AgentShareService
	agents *zhixun.PlatformAgents
}

func (s phase4RouteService) ZhixunPlatformAgents() *zhixun.PlatformAgents { return s.agents }

func TestZhixunPlatformAgentManagementRoutes(t *testing.T) {
	db, err := gorm.Open(postgres.Open("host=/tmp user=unused dbname=unused sslmode=disable"), &gorm.Config{DisableAutomaticPing: true})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	agents := zhixun.NewPlatformAgents(db)
	for _, tc := range []struct {
		name, enabled string
		admin, apiKey bool
		status        int
	}{
		{name: "disabled", status: http.StatusNotFound},
		{name: "workspace admin", enabled: "true", status: http.StatusForbidden},
		{name: "api key", enabled: "true", admin: true, apiKey: true, status: http.StatusForbidden},
		{name: "system admin", enabled: "true", admin: true, status: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZHIXUN_POLICY_ENABLED", tc.enabled)
			r := gin.New()
			r.Use(func(c *gin.Context) {
				ctx := types.WithCaller(c.Request.Context(), types.Caller{UserID: "user", TenantID: 2, Role: types.TenantRoleAdmin})
				ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
				ctx = context.WithValue(ctx, types.SystemAdminContextKey, tc.admin)
				if tc.apiKey {
					ctx = types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{KeyID: 1})
				}
				c.Request = c.Request.WithContext(ctx)
			})
			registerZhixunPlatformAgentRoutes(r.Group("/api/v1"), phase4RouteService{agents: agents}, &rbacGuards{})
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/api/v1/zhixun/admin/platform-agents/sample/publication", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code)
		})
	}
}
