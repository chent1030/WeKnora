package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/mcpserver"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newZhixunTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("LOCAL_STORAGE_BASE_DIR", t.TempDir())
	return NewRouter(RouterParams{
		Config:                  &config.Config{},
		UserService:             zhixunRouteUsers{},
		TenantService:           zhixunRouteTenants{},
		TenantMemberService:     zhixunRouteMembers{},
		AuthHandler:             &handler.AuthHandler{},
		SystemHandler:           &handler.SystemHandler{},
		TenantMemberHandler:     &handler.TenantMemberHandler{},
		TenantInvitationHandler: &handler.TenantInvitationHandler{},
		EmbedChannelHandler:     handler.NewEmbedChannelHandler(zhixunRouteEmbeds{}, nil, nil, nil, nil, nil, nil, nil),
		// Wire optional route registrations so the coverage audit also sees
		// their production templates without starting any backend services.
		EmbedChannelService:      zhixunRouteEmbeds{},
		MCPEndpointHandler:       &handler.MCPEndpointHandler{},
		MCPEndpointService:       &stubMCPEndpointServiceForRoutes{},
		MCPServer:                &mcpserver.Server{},
		AuditLogHandler:          &handler.AuditLogHandler{},
		GraphSearchHandler:       &handler.GraphSearchHandler{},
		TagHandler:               &handler.TagHandler{},
		FAQHandler:               &handler.FAQHandler{},
		MessageSuggestionHandler: &handler.MessageSuggestionHandler{},
		MeEnvVarHandler:          &handler.MeEnvVarHandler{},
		CredentialVaultHandler:   &handler.CredentialVaultHandler{},
		MemoryHandler:            &handler.MemoryHandler{},
		AutomationHandler:        &handler.AutomationHandler{},
	})
}

func TestZhixunAccountRoutesRejectBeforeAuth(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	r := newZhixunTestRouter(t)
	for _, path := range []string{
		"/auth/register",
		"/auth/register-by-invite",
		"/me/invitations/inv-1/accept",
		"/me/invitations/accept-by-token",
		"/tenants/1/invitations",
		"/tenants/1/invite-links",
		"/tenants/1/members",
	} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), "账号由统一认证中心管理")
		})
	}
}

func TestZhixunAccountRoutesDefaultToUpstream(t *testing.T) {
	t.Setenv("ZHIXUN_POLICY_ENABLED", "")
	r := newZhixunTestRouter(t)
	for _, tc := range []struct {
		path string
		code int
	}{
		{path: "/auth/register", code: http.StatusBadRequest},
		{path: "/tenants/1/members", code: http.StatusUnauthorized},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1"+tc.path, nil)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.code, w.Code, w.Body.String())
		})
	}
}

func TestZhixunAuthorizationRunsAfterAuth(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled string
		token   string
		path    string
		method  string
		status  int
		body    string
	}{
		{
			name: "disabled tenant admin reaches DocReader", enabled: "false", token: "admin",
			path: "/system/docreader/reconnect", method: http.MethodPost, status: http.StatusBadRequest,
		},
		{
			name: "enabled tenant admin denied DocReader", enabled: "true", token: "admin",
			path: "/system/docreader/reconnect", method: http.MethodPost, status: http.StatusForbidden,
			body: "system administrator required",
		},
		{
			name: "system admin with workspace Viewer reaches DocReader", enabled: "true", token: "system",
			path: "/system/docreader/reconnect", method: http.MethodPost, status: http.StatusBadRequest,
		},
		{
			name: "Viewer denied embed detail", enabled: "true", token: "viewer",
			path: "/embed-channels/channel-1", method: http.MethodGet, status: http.StatusForbidden,
			body: "system administrator required",
		},
		{
			name: "system administrator reaches embed detail", enabled: "true", token: "system",
			path: "/embed-channels/channel-1", method: http.MethodGet, status: http.StatusOK,
			body: "publish_token",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZHIXUN_POLICY_ENABLED", tc.enabled)
			r := newZhixunTestRouter(t)
			req := httptest.NewRequest(tc.method, "/api/v1"+tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Contains(t, w.Body.String(), tc.body)
		})
	}
}

type zhixunRouteUsers struct{ interfaces.UserService }

func (zhixunRouteUsers) ValidateToken(_ context.Context, token string) (*types.User, uint64, error) {
	return &types.User{ID: token, TenantID: 1, IsActive: true, IsSystemAdmin: token == "system"}, 1, nil
}

type zhixunRouteTenants struct{ interfaces.TenantService }

func (zhixunRouteTenants) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	return &types.Tenant{ID: id}, nil
}

type zhixunRouteMembers struct{ interfaces.TenantMemberService }

func (zhixunRouteMembers) GetMembership(_ context.Context, userID string, _ uint64) (*types.TenantMember, error) {
	role := types.TenantRoleViewer
	if userID == "admin" {
		role = types.TenantRoleAdmin
	}
	return &types.TenantMember{Role: role, Status: types.TenantMemberStatusActive}, nil
}

type zhixunRouteEmbeds struct{ interfaces.EmbedChannelService }

func (zhixunRouteEmbeds) GetOwnedChannel(_ context.Context, tenantID uint64, id string) (*types.EmbedChannel, error) {
	return &types.EmbedChannel{ID: id, TenantID: tenantID, PublishToken: "fixture"}, nil
}

func TestZhixunRouteCoverage(t *testing.T) {
	registered := make(map[string]struct{})
	for _, route := range newZhixunTestRouter(t).Routes() {
		registered[route.Method+" "+route.Path] = struct{}{}
	}
	classified := make(map[string]struct{})
	for _, route := range middleware.ZhixunPolicyRoutes() {
		classified[route] = struct{}{}
		if _, ok := registered[route]; !ok {
			t.Errorf("Zhixun policy route is missing from NewRouter: %s", route)
		}
	}

	var unclassified []string
	for route := range registered {
		method, _, _ := strings.Cut(route, " ")
		switch method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if _, ok := classified[route]; !ok {
				unclassified = append(unclassified, route)
			}
		}
	}
	slices.Sort(unclassified)
	t.Logf("Warning: %d write routes have no explicit Zhixun policy:\n%s", len(unclassified), strings.Join(unclassified, "\n"))
}

func TestZhixunSkillCatalogConfigurationRequiresSystemAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	enforce := true
	g := &rbacGuards{cfg: &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforce}}}
	for _, tc := range []struct {
		name        string
		method      string
		path        string
		role        types.TenantRole
		systemAdmin bool
		want        int
	}{
		{"tenant admin cannot install", http.MethodPost, "/skills/catalog/skill-1/install", types.TenantRoleAdmin, false, http.StatusForbidden},
		{"tenant owner cannot delete", http.MethodDelete, "/skills/catalog/skill-1", types.TenantRoleOwner, false, http.StatusForbidden},
		{"system admin reaches install handler", http.MethodPost, "/skills/catalog/skill-1/install", types.TenantRoleViewer, true, http.StatusInternalServerError},
		{"viewer can read catalog", http.MethodGet, "/skills/catalog", types.TenantRoleViewer, false, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := gin.New()
			engine.Use(middleware.ErrorHandler(), func(c *gin.Context) {
				ctx := types.WithCaller(c.Request.Context(), types.Caller{UserID: "user-1", TenantID: 1, Role: tc.role})
				ctx = context.WithValue(ctx, types.SystemAdminContextKey, tc.systemAdmin)
				c.Request = c.Request.WithContext(ctx)
			})
			RegisterSkillRoutes(engine.Group("/api/v1"), &handler.SkillHandler{}, g)
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest(tc.method, "/api/v1"+tc.path, nil))
			require.Equal(t, tc.want, w.Code, w.Body.String())
			if tc.systemAdmin {
				require.Contains(t, w.Body.String(), "skill catalog is not configured")
			}
		})
	}
}
