package zhixun

import (
	"context"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func canManageAgentAccess(ctx context.Context, caller types.Caller) bool {
	return types.IsSystemAdminFromContext(ctx) || (caller.TenantID != 0 &&
		caller.Role.HasPermission(types.TenantRoleAdmin))
}

func tenantAdminCaller(ctx context.Context) (types.Caller, error) {
	caller, ok := BrowserCaller(ctx)
	if !ok || !canManageAgentAccess(ctx, caller) {
		return types.Caller{}, ErrPlatformAgentForbidden
	}
	return caller, nil
}

func isPlatformAgentPublished(db *gorm.DB, source uint64, id string) (bool, error) {
	var published bool
	err := db.Raw(`SELECT EXISTS (SELECT 1 FROM zx_role_agent_grants
        WHERE tenant_id = 0 AND source_tenant_id = ? AND agent_id = ? AND role_key = '')`, source, id).Scan(&published).Error
	return published, err
}

func (s *PlatformAgents) ChangeTenantRoleGrant(ctx context.Context, agentID, roleKey string, grant bool) error {
	caller, err := tenantAdminCaller(ctx)
	if err != nil || caller.TenantID == 0 {
		return ErrPlatformAgentForbidden
	}
	roleKey = strings.TrimSpace(roleKey)
	if roleKey == "" {
		return ErrPlatformAgentUnavailable
	}
	return s.changeRoleGrant(ctx, agentID, roleKey, caller.UserID, caller.TenantID, grant)
}

func (s *PlatformAgents) TenantRoleGrants(ctx context.Context, agentID string) ([]string, error) {
	caller, err := tenantAdminCaller(ctx)
	if err != nil || caller.TenantID == 0 {
		return nil, ErrPlatformAgentForbidden
	}
	return s.roleGrants(ctx, agentID, caller.TenantID)
}

type TenantRole struct {
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
}

func (s *PlatformAgents) TenantRoles(ctx context.Context, targetTenant ...uint64) ([]TenantRole, error) {
	caller, err := tenantAdminCaller(ctx)
	if err != nil {
		return nil, err
	}
	tenantID := caller.TenantID
	if len(targetTenant) > 0 {
		if !types.IsSystemAdminFromContext(ctx) || len(targetTenant) != 1 {
			return nil, ErrPlatformAgentForbidden
		}
		tenantID = targetTenant[0]
	}
	if tenantID == 0 {
		return nil, ErrPlatformAgentForbidden
	}
	keys := []string{}
	err = s.query(ctx).Table("zx_user_roles").Where("tenant_id = ? AND role_key <> ''", tenantID).
		Distinct().Pluck("role_key", &keys).Error
	if err != nil {
		return nil, err
	}
	sort.Strings(keys)
	catalog, _ := RoleCatalog(ctx)
	sort.Slice(catalog, func(i, j int) bool { return catalog[i].Key < catalog[j].Key })
	roles := make([]TenantRole, 0, len(catalog)+len(keys))
	seen := make(map[string]bool, len(catalog))
	for _, role := range catalog {
		roles = append(roles, TenantRole(role))
		seen[role.Key] = true
	}
	for _, key := range keys {
		if !seen[key] {
			roles = append(roles, TenantRole{Key: key})
		}
	}
	return roles, nil
}

type TenantPlatformAgent struct {
	PlatformAgent
	RoleGrants []string `json:"role_grants"`
}

func (s *PlatformAgents) TenantCatalog(ctx context.Context) ([]TenantPlatformAgent, error) {
	caller, err := tenantAdminCaller(ctx)
	if err != nil || caller.TenantID == 0 {
		return nil, ErrPlatformAgentForbidden
	}
	catalog := []PlatformAgent{}
	err = catalogQuery(s.query(ctx), caller, ` AND a.deleted_at IS NULL AND (
		EXISTS (SELECT 1 FROM zx_role_agent_grants p WHERE p.source_tenant_id = a.tenant_id AND p.agent_id = a.id AND p.role_key = '')
		OR EXISTS (SELECT 1 FROM zx_role_agent_grants g WHERE g.tenant_id = ? AND g.source_tenant_id = a.tenant_id AND g.agent_id = a.id)
	) ORDER BY a.name, a.id`, caller.TenantID).Scan(&catalog).Error
	if err != nil {
		return nil, err
	}
	var grants []struct {
		AgentID string
		RoleKey string
	}
	err = s.query(ctx).Raw(`SELECT g.agent_id, g.role_key FROM zx_role_agent_grants g
        JOIN zx_uaa_tenants p ON p.tenant_id = g.source_tenant_id AND p.uaa_tenant_id = ''
        WHERE g.tenant_id = ? ORDER BY g.role_key`, caller.TenantID).Scan(&grants).Error
	if err != nil {
		return nil, err
	}
	byAgent := make(map[string][]string)
	for _, grant := range grants {
		byAgent[grant.AgentID] = append(byAgent[grant.AgentID], grant.RoleKey)
	}
	result := make([]TenantPlatformAgent, 0, len(catalog))
	for _, agent := range catalog {
		result = append(result, TenantPlatformAgent{PlatformAgent: agent, RoleGrants: append([]string{}, byAgent[agent.ID]...)})
	}
	return result, nil
}
