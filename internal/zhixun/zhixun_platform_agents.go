package zhixun

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	ErrPlatformAgentUnavailable = errors.New("platform agent unavailable")
	ErrPlatformAgentForbidden   = errors.New("platform agent access denied")
	ErrPlatformAgentConflict    = errors.New("platform agent access state has changed")
)

// PlatformAgents stores and evaluates the grants that authorize platform QA.
type PlatformAgents struct {
	db *gorm.DB
}

func NewPlatformAgents(db *gorm.DB) *PlatformAgents {
	return &PlatformAgents{db: db}
}

func (s *PlatformAgents) Enabled() bool {
	return PolicyEnabled() && s != nil && s.db != nil && s.db.Dialector.Name() == "postgres"
}

func (s *PlatformAgents) query(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

type platformAgentsContextKey struct{}

func WithPlatformAgents(ctx context.Context, agents *PlatformAgents) context.Context {
	if !agents.Enabled() {
		return ctx
	}
	return context.WithValue(ctx, platformAgentsContextKey{}, agents)
}

func PlatformAgentsFromContext(ctx context.Context) *PlatformAgents {
	agents, _ := ctx.Value(platformAgentsContextKey{}).(*PlatformAgents)
	return agents
}

func platformTenant(db *gorm.DB) (uint64, error) {
	var id uint64
	err := db.Raw("SELECT tenant_id FROM zx_uaa_tenants WHERE uaa_tenant_id = ''").Scan(&id).Error
	return id, err
}

func (s *PlatformAgents) Tenant(ctx context.Context) (uint64, error) {
	if !s.Enabled() {
		return 0, nil
	}
	return platformTenant(s.query(ctx))
}

// BrowserCaller uses the immutable caller identity established by Auth.
func BrowserCaller(ctx context.Context) (types.Caller, bool) {
	caller := types.CallerFromContext(ctx)
	_, isAPIKey := types.TenantAPIKeyScopeFromContext(ctx)
	return caller, !isAPIKey && caller.UserID != "" && types.PrincipalAuthSourceFromContext(ctx) == types.AuthSourceWeb
}

const platformAgentsQuery = `
	SELECT a.id, a.tenant_id AS source_tenant_id, a.name, (a.deleted_at IS NULL) AS active, COALESCE(a.description, '') AS description, COALESCE(a.avatar, '') AS avatar,
	       COALESCE(a.config->>'agent_mode', '') AS agent_mode,
	       EXISTS (SELECT 1 FROM zx_role_agent_grants p WHERE p.source_tenant_id = a.tenant_id
	               AND p.agent_id = a.id AND p.role_key = '') AS published,
	       (EXISTS (SELECT 1 FROM zx_role_agent_grants g
	                JOIN zx_user_roles r ON r.role_key = g.role_key AND r.user_id = ? AND r.tenant_id = ?
	                WHERE g.source_tenant_id = a.tenant_id AND g.agent_id = a.id AND g.role_key <> '' AND g.tenant_id IN (0, r.tenant_id))
	        OR EXISTS (SELECT 1 FROM zx_user_agent_grants g
	                   WHERE g.user_id = ? AND g.tenant_id = ? AND g.source_tenant_id = a.tenant_id AND g.agent_id = a.id)) AS authorized,
	       (SELECT status FROM zx_agent_access_requests r WHERE r.user_id = ? AND r.tenant_id = ?
	        AND r.source_tenant_id = a.tenant_id AND r.agent_id = a.id
	        ORDER BY r.created_at DESC, r.id DESC LIMIT 1) AS request_status
	FROM custom_agents a JOIN zx_uaa_tenants p ON p.tenant_id = a.tenant_id AND p.uaa_tenant_id = ''
	WHERE NOT a.is_builtin AND a.id NOT LIKE 'builtin-%'`

// PlatformAgent is the public projection for the catalog and chat picker.
type PlatformAgent struct {
	ID             string  `json:"id"`
	SourceTenantID uint64  `json:"source_tenant_id,string"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Avatar         string  `json:"avatar"`
	AgentMode      string  `json:"agent_mode"`
	Active         bool    `json:"-"`
	Published      bool    `json:"published"`
	Authorized     bool    `json:"authorized"`
	RequestStatus  *string `json:"request_status,omitempty"`
}

func catalogQuery(db *gorm.DB, caller types.Caller, suffix string, extra ...any) *gorm.DB {
	args := []any{caller.UserID, caller.TenantID, caller.UserID, caller.TenantID, caller.UserID, caller.TenantID}
	return db.Raw(platformAgentsQuery+suffix, append(args, extra...)...)
}

func (s *PlatformAgents) Catalog(ctx context.Context, includeDrafts bool) ([]PlatformAgent, error) {
	caller, ok := BrowserCaller(ctx)
	if !ok || (!includeDrafts && caller.TenantID == 0) || (includeDrafts && !types.IsSystemAdminFromContext(ctx)) {
		return nil, ErrPlatformAgentForbidden
	}
	list := []PlatformAgent{}
	filter := " AND a.deleted_at IS NULL ORDER BY a.name, a.id"
	if !includeDrafts {
		filter = ` AND EXISTS (SELECT 1 FROM zx_role_agent_grants p
			WHERE p.source_tenant_id = a.tenant_id AND p.agent_id = a.id AND p.role_key = '')` + filter
	}
	err := catalogQuery(s.query(ctx), caller, filter).Scan(&list).Error
	return list, err
}

// Resolve intercepts a platform-owned candidate before organization sharing.
// A denied candidate is handled so a stale share cannot grant access.
func (s *PlatformAgents) Resolve(ctx context.Context, tenantID uint64, agentID string, source uint64) (
	agent *types.CustomAgent, handled bool, err error,
) {
	if !s.Enabled() || agentID == "" || types.IsBuiltinAgentID(agentID) {
		return nil, false, nil
	}
	caller, browser := BrowserCaller(ctx)
	var candidate PlatformAgent
	err = catalogQuery(s.query(ctx), caller, " AND a.id = ?", agentID).Scan(&candidate).Error
	if err != nil {
		return nil, true, ErrPlatformAgentForbidden
	}
	if candidate.ID == "" {
		// An explicit platform selector must not fall through even if the
		// agent was deleted or shares still reference the ID.
		if source != 0 {
			platformID, lookupErr := s.Tenant(ctx)
			if lookupErr != nil || platformID == source {
				return nil, true, ErrPlatformAgentUnavailable
			}
		}
		return nil, false, nil
	}
	if !browser || caller.TenantID == 0 || caller.TenantID != tenantID ||
		(source != 0 && source != candidate.SourceTenantID) || !candidate.Active || !candidate.Published || !candidate.Authorized {
		return nil, true, ErrPlatformAgentUnavailable
	}
	var result types.CustomAgent
	if err := s.query(ctx).Take(&result, "id = ? AND tenant_id = ?", agentID, candidate.SourceTenantID).Error; err != nil {
		return nil, true, ErrPlatformAgentUnavailable
	}
	return &result, true, nil
}

// PlatformAgentAccessRequest is the review history for one user and workspace.
type PlatformAgentAccessRequest struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	TenantID       uint64     `json:"tenant_id,string"`
	AgentID        string     `json:"agent_id"`
	SourceTenantID uint64     `json:"source_tenant_id,string"`
	Status         string     `json:"status"`
	Reason         string     `json:"reason"`
	ReviewedBy     *string    `json:"reviewed_by,omitempty"`
	ReviewedAt     *time.Time `json:"reviewed_at,omitempty"`
	ReviewNote     string     `json:"review_note"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	AgentName      string     `json:"agent_name"`
	Granted        bool       `json:"granted"`
}

func platformAgentID(db *gorm.DB, id string, lock bool) (uint64, error) {
	var tenantID uint64
	sql := `SELECT a.tenant_id FROM custom_agents a JOIN zx_uaa_tenants p ON p.tenant_id = a.tenant_id
		WHERE p.uaa_tenant_id = '' AND a.id = ? AND a.deleted_at IS NULL AND NOT a.is_builtin
		AND a.id NOT LIKE 'builtin-%'`
	if lock {
		sql += " FOR UPDATE OF a"
	}
	if err := db.Raw(sql, id).Scan(&tenantID).Error; err != nil {
		return 0, err
	}
	if tenantID == 0 {
		return 0, ErrPlatformAgentUnavailable
	}
	return tenantID, nil
}
