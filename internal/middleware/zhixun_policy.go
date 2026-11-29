package middleware

import (
	"context"
	"net/http"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/gin-gonic/gin"
)

type zhixunRouteRule uint8

const (
	zhixunKeepRoute zhixunRouteRule = iota
	zhixunBlockAccount
	zhixunSystemAdmin
	zhixunIntegrationKV
	zhixunWorkspaceAdmin
)

// zhixunRoutes uses method and Gin's exact route template. Infrastructure
// routes come from docs/zhixun/phase0-findings.md Q2 table T1. Account routes
// come from Q6 (R1/D1). Embed detail is the D3 read exception.
var zhixunRoutes = map[string]zhixunRouteRule{
	"POST /api/v1/auth/register":                  zhixunBlockAccount,
	"POST /api/v1/auth/register-by-invite":        zhixunBlockAccount,
	"POST /api/v1/me/invitations/:inv_id/accept":  zhixunBlockAccount,
	"POST /api/v1/me/invitations/accept-by-token": zhixunBlockAccount,
	"POST /api/v1/tenants/:id/invitations":        zhixunBlockAccount,
	"POST /api/v1/tenants/:id/invite-links":       zhixunBlockAccount,
	"POST /api/v1/tenants/:id/members":            zhixunBlockAccount,

	"POST /api/v1/models":                          zhixunSystemAdmin,
	"POST /api/v1/models/:id/debug":                zhixunSystemAdmin,
	"POST /api/v1/models/:id/copy":                 zhixunSystemAdmin,
	"PUT /api/v1/models/:id":                       zhixunSystemAdmin,
	"PATCH /api/v1/models/:id":                     zhixunSystemAdmin,
	"DELETE /api/v1/models/:id":                    zhixunSystemAdmin,
	"PUT /api/v1/models/:id/credentials":           zhixunSystemAdmin,
	"DELETE /api/v1/models/:id/credentials/:field": zhixunSystemAdmin,

	"PUT /api/v1/sandbox-configs/workspace-policy":                    zhixunSystemAdmin,
	"POST /api/v1/sandbox-configs/templates/query":                    zhixunSystemAdmin,
	"POST /api/v1/sandbox-configs":                                    zhixunSystemAdmin,
	"PUT /api/v1/sandbox-configs/:id":                                 zhixunSystemAdmin,
	"DELETE /api/v1/sandbox-configs/:id":                              zhixunSystemAdmin,
	"POST /api/v1/sandbox-configs/:id/user-sandboxes/:digest/release": zhixunSystemAdmin,

	"POST /api/v1/initialization/ollama/models/check":    zhixunSystemAdmin,
	"POST /api/v1/initialization/ollama/models/download": zhixunSystemAdmin,
	"POST /api/v1/initialization/remote/check":           zhixunSystemAdmin,
	"POST /api/v1/initialization/embedding/test":         zhixunSystemAdmin,
	"POST /api/v1/initialization/rerank/check":           zhixunSystemAdmin,
	"POST /api/v1/initialization/asr/check":              zhixunSystemAdmin,
	"POST /api/v1/initialization/multimodal/test":        zhixunSystemAdmin,
	"POST /api/v1/initialization/extract/text-relation":  zhixunSystemAdmin,
	"POST /api/v1/initialization/extract/fabri-tag":      zhixunSystemAdmin,
	"POST /api/v1/initialization/extract/fabri-text":     zhixunSystemAdmin,

	"POST /api/v1/mcp-services":                                 zhixunSystemAdmin,
	"PUT /api/v1/mcp-services/:id":                              zhixunSystemAdmin,
	"DELETE /api/v1/mcp-services/:id":                           zhixunSystemAdmin,
	"POST /api/v1/mcp-services/:id/test":                        zhixunSystemAdmin,
	"POST /api/v1/mcp-services/:id/metadata/refresh":            zhixunSystemAdmin,
	"POST /api/v1/mcp-services/:id/usage-instructions/generate": zhixunSystemAdmin,
	"PUT /api/v1/mcp-services/:id/credentials":                  zhixunSystemAdmin,
	"DELETE /api/v1/mcp-services/:id/credentials/:field":        zhixunSystemAdmin,

	"POST /api/v1/web-search-providers/test":                     zhixunSystemAdmin,
	"POST /api/v1/web-search-providers":                          zhixunSystemAdmin,
	"PUT /api/v1/web-search-providers/:id":                       zhixunSystemAdmin,
	"PATCH /api/v1/web-search-providers/:id":                     zhixunSystemAdmin,
	"DELETE /api/v1/web-search-providers/:id":                    zhixunSystemAdmin,
	"PUT /api/v1/web-search-providers/:id/credentials":           zhixunSystemAdmin,
	"DELETE /api/v1/web-search-providers/:id/credentials/:field": zhixunSystemAdmin,
	"POST /api/v1/web-search-providers/:id/test":                 zhixunSystemAdmin,

	"POST /api/v1/vector-stores/test":     zhixunSystemAdmin,
	"POST /api/v1/vector-stores":          zhixunSystemAdmin,
	"PUT /api/v1/vector-stores/:id":       zhixunSystemAdmin,
	"DELETE /api/v1/vector-stores/:id":    zhixunSystemAdmin,
	"POST /api/v1/vector-stores/:id/test": zhixunSystemAdmin,

	"POST /api/v1/storage-backends/test":       zhixunSystemAdmin,
	"POST /api/v1/storage-backends":            zhixunSystemAdmin,
	"PUT /api/v1/storage-backends/:id":         zhixunSystemAdmin,
	"DELETE /api/v1/storage-backends/:id":      zhixunSystemAdmin,
	"POST /api/v1/storage-backends/:id/test":   zhixunSystemAdmin,
	"PUT /api/v1/storage-backends/:id/default": zhixunSystemAdmin,

	"POST /api/v1/datasource/validate-credentials":   zhixunSystemAdmin,
	"POST /api/v1/datasource/:id/validate":           zhixunSystemAdmin,
	"POST /api/v1/datasource/:id/resource-ancestors": zhixunSystemAdmin,
	"POST /api/v1/weknoracloud/credentials":          zhixunSystemAdmin,
	"POST /api/v1/system/parser-engines/check":       zhixunSystemAdmin,
	"POST /api/v1/system/docreader/reconnect":        zhixunSystemAdmin,
	"POST /api/v1/system/storage-engine-check":       zhixunSystemAdmin,
	"POST /api/v1/system/sandbox-check":              zhixunSystemAdmin,
	"PUT /api/v1/tenants/kv/:key":                    zhixunIntegrationKV,
	"GET /api/v1/embed-channels/:channel_id":         zhixunWorkspaceAdmin,

	// Explicitly retained endpoints keep their existing route guards.
	"POST /api/v1/datasource":                                    zhixunKeepRoute,
	"PUT /api/v1/datasource/:id":                                 zhixunKeepRoute,
	"PATCH /api/v1/datasource/:id/sync-settings":                 zhixunKeepRoute,
	"DELETE /api/v1/datasource/:id":                              zhixunKeepRoute,
	"PUT /api/v1/datasource/:id/credentials":                     zhixunKeepRoute,
	"DELETE /api/v1/datasource/:id/credentials/:field":           zhixunKeepRoute,
	"POST /api/v1/datasource/:id/sync":                           zhixunKeepRoute,
	"POST /api/v1/datasource/:id/pause":                          zhixunKeepRoute,
	"POST /api/v1/datasource/:id/resume":                         zhixunKeepRoute,
	"POST /api/v1/agents/:id/im-channels":                        zhixunKeepRoute,
	"PUT /api/v1/im-channels/:id":                                zhixunKeepRoute,
	"DELETE /api/v1/im-channels/:id":                             zhixunKeepRoute,
	"POST /api/v1/im-channels/:id/toggle":                        zhixunKeepRoute,
	"POST /api/v1/wechat/qrcode":                                 zhixunKeepRoute,
	"POST /api/v1/wechat/qrcode/status":                          zhixunKeepRoute,
	"POST /api/v1/agents/:id/embed-channels":                     zhixunKeepRoute,
	"PUT /api/v1/embed-channels/:channel_id":                     zhixunKeepRoute,
	"DELETE /api/v1/embed-channels/:channel_id":                  zhixunKeepRoute,
	"POST /api/v1/embed-channels/:channel_id/rotate-token":       zhixunKeepRoute,
	"POST /api/v1/embed-channels/:channel_id/preview-session":    zhixunKeepRoute,
	"POST /api/v1/mcp-endpoints":                                 zhixunKeepRoute,
	"PUT /api/v1/mcp-endpoints/:endpoint_id":                     zhixunKeepRoute,
	"DELETE /api/v1/mcp-endpoints/:endpoint_id":                  zhixunKeepRoute,
	"POST /api/v1/mcp-endpoints/:endpoint_id/rotate-token":       zhixunKeepRoute,
	"PUT /api/v1/mcp-services/:id/tool-approvals/:tool_name":     zhixunKeepRoute,
	"POST /api/v1/sandbox-configs/:id/skills":                    zhixunKeepRoute,
	"POST /api/v1/sandbox-configs/:id/skills/:skillId/reinstall": zhixunKeepRoute,
	"POST /api/v1/sandbox-configs/:id/skills/:skillId/guidance":  zhixunKeepRoute,
	"POST /api/v1/sandbox-configs/:id/skills/:skillId/stop":      zhixunKeepRoute,
	"PATCH /api/v1/sandbox-configs/:id/skills/:skillId":          zhixunKeepRoute,
	"DELETE /api/v1/sandbox-configs/:id/skills/:skillId":         zhixunKeepRoute,
	"POST /api/v1/system/admin/users/create":                     zhixunKeepRoute,
	"PUT /api/v1/tenants/:id/members/:user_id":                   zhixunKeepRoute,
	"DELETE /api/v1/tenants/:id/members/:user_id":                zhixunKeepRoute,
	"DELETE /api/v1/tenants/:id/invitations/:inv_id":             zhixunKeepRoute,
	"POST /api/v1/tenants/:id/leave":                             zhixunKeepRoute,
	"POST /api/v1/me/invitations/:inv_id/decline":                zhixunKeepRoute,
	"POST /api/v1/tenants/:id/api-principal-test-token":          zhixunKeepRoute,
	"POST /api/v1/initialization/initialize/:kbId":               zhixunKeepRoute,
	"PUT /api/v1/initialization/config/:kbId":                    zhixunKeepRoute,
	"POST /api/v1/models/catalog/resolve":                        zhixunKeepRoute,
	"POST /api/v1/image-pipelines/validate":                      zhixunKeepRoute,
}

// ZhixunPolicyRoutes lists the protected and explicitly retained method/template pairs.
func ZhixunPolicyRoutes() []string {
	routes := make([]string, 0, len(zhixunRoutes))
	for route := range zhixunRoutes {
		routes = append(routes, route)
	}
	return routes
}

// ZhixunBlockAccountRoutes runs before Auth, including for public registration.
func ZhixunBlockAccountRoutes() gin.HandlerFunc {
	return func(c *gin.Context) {
		if zhixun.PolicyEnabled() && zhixunRoutes[c.Request.Method+" "+c.FullPath()] == zhixunBlockAccount {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": zhixun.AccountManagedMessage})
		}
	}
}

// ZhixunAuthorizeRoutes runs after Auth and the API-key capability gate.
func ZhixunAuthorizeRoutes(cfg *config.Config) gin.HandlerFunc {
	systemAdmin := RequireSystemAdmin(cfg)
	denyAPIKey := DenyAPIKeyPrincipal()
	// Embed detail exposes a credential, so enforce its role floor even
	// when the upstream tenant RBAC rollout flag is in monitor mode.
	enforceRBAC := true
	tenant := config.TenantConfig{EnableRBAC: &enforceRBAC}
	if cfg != nil && cfg.Tenant != nil {
		tenant.EnableCrossTenantAccess = cfg.Tenant.EnableCrossTenantAccess
	}
	workspaceAdmin := RequireRole(types.TenantRoleAdmin, &config.Config{Tenant: &tenant})

	return func(c *gin.Context) {
		if !zhixun.PolicyEnabled() {
			return
		}
		switch zhixunRoutes[c.Request.Method+" "+c.FullPath()] {
		case zhixunWorkspaceAdmin:
			workspaceAdmin(c)
		case zhixunIntegrationKV:
			// Use the same normalization as TenantHandler.UpdateTenantKV.
			switch secutils.SanitizeForLog(c.Param("key")) {
			case "web-search-config", "parser-engine-config", "storage-engine-config":
				authorizeZhixunSystemAdmin(c, systemAdmin, denyAPIKey)
			}
		case zhixunSystemAdmin:
			authorizeZhixunSystemAdmin(c, systemAdmin, denyAPIKey)
		}
	}
}

func authorizeZhixunSystemAdmin(c *gin.Context, systemAdmin, denyAPIKey gin.HandlerFunc) {
	ctx := c.Request.Context()
	if _, ok := types.TenantAPIKeyScopeFromContext(ctx); ok {
		// These operations require IsSystemAdmin on a user. The API-key
		// capability gate has already run, including its default-deny check.
		denyAPIKey(c)
		return
	}
	if types.IsSystemAdminFromContext(ctx) {
		caller := types.CallerFromContext(ctx)
		if !caller.Role.HasPermission(types.TenantRoleAdmin) {
			// This request has already authenticated into its workspace.
			// Satisfy downstream Admin checks for this operation only.
			caller.Role = types.TenantRoleAdmin
			ctx = types.WithCaller(ctx, caller)
			ctx = context.WithValue(ctx, types.TenantRoleContextKey, caller.Role)
			c.Request = c.Request.WithContext(ctx)
			c.Set(types.TenantRoleContextKey.String(), caller.Role)
		}
	}
	systemAdmin(c)
}
