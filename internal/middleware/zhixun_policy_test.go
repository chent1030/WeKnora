package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type zhixunPolicyCase struct {
	method   string
	template string
	url      string
}

func TestZhixunRoutePolicy(t *testing.T) {
	for _, route := range []zhixunPolicyCase{
		{method: "POST", template: "/models", url: "/models"},
		{method: "PUT", template: "/models/:id", url: "/models/model-1"},
		{method: "PATCH", template: "/models/:id", url: "/models/model-1"},
		{method: "PUT", template: "/models/:id/credentials", url: "/models/model-1/credentials"},
		{method: "DELETE", template: "/models/:id/credentials/:field", url: "/models/model-1/credentials/token"},
		{method: "PUT", template: "/sandbox-configs/workspace-policy", url: "/sandbox-configs/workspace-policy"},
		{method: "POST", template: "/initialization/embedding/test", url: "/initialization/embedding/test"},
		{method: "POST", template: "/mcp-services/:id/metadata/refresh", url: "/mcp-services/mcp-1/metadata/refresh"},
		{method: "POST", template: "/web-search-providers", url: "/web-search-providers"},
		{method: "POST", template: "/vector-stores", url: "/vector-stores"},
		{method: "PUT", template: "/storage-backends/:id/default", url: "/storage-backends/backend-1/default"},
		{method: "POST", template: "/datasource/validate-credentials", url: "/datasource/validate-credentials"},
		{method: "POST", template: "/weknoracloud/credentials", url: "/weknoracloud/credentials"},
		{method: "POST", template: "/system/docreader/reconnect", url: "/system/docreader/reconnect"},
		{method: "POST", template: "/system/parser-engines/check", url: "/system/parser-engines/check"},
		{method: "PUT", template: "/tenants/kv/:key", url: "/tenants/kv/web-search-config"},
		{method: "PUT", template: "/tenants/kv/:key", url: "/tenants/kv/parser-engine-config"},
		{method: "PUT", template: "/tenants/kv/:key", url: "/tenants/kv/storage-engine-config"},
	} {
		t.Run(route.method+" "+route.url, func(t *testing.T) {
			t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
			w := runZhixunPolicy(t, route, types.TenantRoleAdmin, false, true)
			require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())

			t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
			w = runZhixunPolicy(t, route, types.TenantRoleAdmin, false, false)
			require.Equal(t, http.StatusForbidden, w.Code)
			require.JSONEq(t, "{\"error\":\"Forbidden: system administrator required\"}", w.Body.String())

			w = runZhixunPolicy(t, route, types.TenantRoleViewer, true, true)
			require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
		})
	}
}

func TestZhixunPreservesTenantRoutes(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	for _, route := range []zhixunPolicyCase{
		{method: "POST", template: "/datasource", url: "/datasource"},
		{method: "PUT", template: "/datasource/:id", url: "/datasource/ds-1"},
		{method: "DELETE", template: "/datasource/:id", url: "/datasource/ds-1"},
		{method: "PUT", template: "/im-channels/:id", url: "/im-channels/im-1"},
		{method: "POST", template: "/embed-channels/:channel_id/rotate-token", url: "/embed-channels/em-1/rotate-token"},
		{method: "POST", template: "/mcp-endpoints", url: "/mcp-endpoints"},
		{method: "PUT", template: "/mcp-services/:id/tool-approvals/:tool_name", url: "/mcp-services/mcp-1/tool-approvals/tool-1"},
		{method: "POST", template: "/sandbox-configs/:id/skills", url: "/sandbox-configs/sandbox-1/skills"},
		{method: "PUT", template: "/tenants/kv/:key", url: "/tenants/kv/assistant-config"},
		{method: "GET", template: "/tenants/kv/:key", url: "/tenants/kv/storage-engine-config"},
		{method: "GET", template: "/models", url: "/models"},
		{method: "PUT", template: "/tenants/:id/members/:user_id", url: "/tenants/1/members/user-1"},
		{method: "DELETE", template: "/tenants/:id/members/:user_id", url: "/tenants/1/members/user-1"},
	} {
		t.Run(route.method+" "+route.url, func(t *testing.T) {
			w := runZhixunPolicy(t, route, types.TenantRoleAdmin, false, true)
			require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
		})
	}
}

func TestZhixunFlagAndRetainedRoutes(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
	urlForTemplate := strings.NewReplacer(
		":channel_id", "channel-1", ":endpoint_id", "endpoint-1", ":inv_id", "invite-1",
		":user_id", "user-1", ":tool_name", "tool-1", ":skillId", "skill-1",
		":digest", "digest-1", ":field", "token", ":kbId", "kb-1", ":key", "web-search-config", ":id", "1",
	)
	for template, rule := range zhixunRoutes {
		t.Run(template, func(t *testing.T) {
			method, template, _ := strings.Cut(template, " ")
			path := strings.TrimPrefix(template, "/api/v1")
			route := zhixunPolicyCase{method: method, template: path, url: urlForTemplate.Replace(path)}
			w := runZhixunPolicy(t, route, types.TenantRoleAdmin, false, true)
			require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
			if rule == zhixunKeepRoute {
				t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
				w = runZhixunPolicy(t, route, types.TenantRoleAdmin, false, true)
				require.Equal(t, http.StatusNoContent, w.Code, w.Body.String())
			}
		})
	}
}

func TestZhixunEmbedDetailRequiresAdmin(t *testing.T) {
	route := zhixunPolicyCase{method: "GET", template: "/embed-channels/:channel_id", url: "/embed-channels/em-1"}
	for _, tc := range []struct {
		name    string
		enabled string
		role    types.TenantRole
		status  int
	}{
		{name: "disabled viewer", enabled: "false", role: types.TenantRoleViewer, status: http.StatusNoContent},
		{name: "enabled viewer", enabled: "true", role: types.TenantRoleViewer, status: http.StatusForbidden},
		{name: "enabled admin", enabled: "true", role: types.TenantRoleAdmin, status: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZHIXUN_POLICY_ENABLED", tc.enabled)
			cfg := cfgRBAC(false)
			engine := gin.New()
			engine.Use(ZhixunAuthorizeRoutes(cfg))
			engine.GET("/api/v1"+route.template, RequireRole(types.TenantRoleViewer, cfg), zhixunNoContent)
			req := httptest.NewRequest(route.method, "/api/v1"+route.url, nil)
			ctx := context.WithValue(req.Context(), types.TenantRoleContextKey, tc.role)
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req.WithContext(ctx))
			require.Equal(t, tc.status, w.Code, w.Body.String())
		})
	}
}

func TestZhixunPolicyKeepsAPIKeyGate(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	engine := gin.New()
	gate := NewAPIKeyRouteAuthorizer()
	gate.Register("POST", "/api/v1/models", APIKeyRoutePolicy{RequireFullAccess: true})
	engine.Use(gate.Middleware(), ZhixunAuthorizeRoutes(cfgRBAC(true)))
	engine.POST("/api/v1/models", zhixunNoContent)
	engine.POST("/api/v1/unlisted", zhixunNoContent)

	for _, tc := range []struct {
		name    string
		path    string
		scope   types.APIKeyScopeType
		message string
	}{
		{
			name: "tenant key", path: "/models",
			message: "Forbidden: API keys cannot access this endpoint",
		},
		{
			name: "platform key", path: "/models", scope: types.APIKeyScopePlatform,
			message: "Forbidden: API keys cannot access this endpoint",
		},
		{
			name: "undeclared route", path: "/unlisted",
			message: "Forbidden: API key scope does not allow this operation",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1"+tc.path, nil)
			ctx := types.WithTenantAPIKeyScope(req.Context(), types.TenantAPIKeyScope{ScopeType: tc.scope, FullAccess: true})
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req.WithContext(ctx))
			require.Equal(t, http.StatusForbidden, w.Code)
			require.JSONEq(t, "{\"error\":\""+tc.message+"\"}", w.Body.String())
		})
	}
}

func runZhixunPolicy(
	t *testing.T, route zhixunPolicyCase, role types.TenantRole, systemAdmin, tenantRBAC bool,
) *httptest.ResponseRecorder {
	t.Helper()
	cfg := cfgRBAC(tenantRBAC)
	engine := gin.New()
	engine.Use(ZhixunBlockAccountRoutes(), ZhixunAuthorizeRoutes(cfg))
	engine.Handle(route.method, "/api/v1"+route.template, RequireRole(types.TenantRoleAdmin, cfg), zhixunNoContent)
	req := httptest.NewRequest(route.method, "/api/v1"+route.url, nil)
	ctx := context.WithValue(req.Context(), types.TenantRoleContextKey, role)
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, systemAdmin)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req.WithContext(ctx))
	return w
}

func zhixunNoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}
