package zhixun

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func adminCaller(ctx context.Context) (types.Caller, error) {
	caller, ok := BrowserCaller(ctx)
	if !ok || !types.IsSystemAdminFromContext(ctx) {
		return types.Caller{}, ErrPlatformAgentForbidden
	}
	return caller, nil
}

func (s *PlatformAgents) Publish(ctx context.Context, id string, publish bool) error {
	caller, err := adminCaller(ctx)
	if err != nil {
		return err
	}
	return s.changeRoleGrant(ctx, id, "", caller.UserID, 0, publish)
}

func (s *PlatformAgents) ChangeRoleGrant(ctx context.Context, id, key string, grant bool) error {
	caller, err := adminCaller(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return ErrPlatformAgentUnavailable
	}
	return s.changeRoleGrant(ctx, id, key, caller.UserID, 0, grant)
}

func (s *PlatformAgents) changeRoleGrant(ctx context.Context, id, key, admin string, tenantID uint64, grant bool) error {
	return s.query(ctx).Transaction(func(tx *gorm.DB) error {
		source, err := platformAgentID(tx, id, true)
		if err != nil {
			return err
		}
		if grant && tenantID != 0 {
			published, err := isPlatformAgentPublished(tx, source, id)
			if err != nil {
				return err
			}
			if !published {
				return ErrPlatformAgentUnavailable
			}
		}
		if !grant {
			return tx.Exec(`DELETE FROM zx_role_agent_grants
				WHERE tenant_id = ? AND source_tenant_id = ? AND agent_id = ? AND role_key = ?`, tenantID, source, id, key).Error
		}
		return tx.Exec(`INSERT INTO zx_role_agent_grants (tenant_id, source_tenant_id, agent_id, role_key, granted_by)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, tenantID, source, id, key, admin).Error
	})
}

func (s *PlatformAgents) RoleGrants(ctx context.Context, id string) ([]string, error) {
	if _, err := adminCaller(ctx); err != nil {
		return nil, err
	}
	return s.roleGrants(ctx, id, 0)
}

func (s *PlatformAgents) roleGrants(ctx context.Context, id string, tenantID uint64) ([]string, error) {
	db := s.query(ctx)
	source, err := platformAgentID(db, id, false)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	err = db.Table("zx_role_agent_grants").Where("tenant_id = ? AND source_tenant_id = ? AND agent_id = ? AND role_key <> ''", tenantID, source, id).
		Order("role_key").Pluck("role_key", &keys).Error
	return keys, err
}

func (s *PlatformAgents) RequestAccess(ctx context.Context, agentID, reason string) (string, error) {
	caller, ok := BrowserCaller(ctx)
	if !ok || caller.TenantID == 0 {
		return "", ErrPlatformAgentForbidden
	}
	requestID := uuid.NewString()
	err := s.query(ctx).Transaction(func(tx *gorm.DB) error {
		source, err := platformAgentID(tx, agentID, true)
		if err != nil {
			return err
		}
		var agent PlatformAgent
		if err := catalogQuery(tx, caller, " AND a.id = ?", agentID).Scan(&agent).Error; err != nil {
			return err
		}
		if !agent.Published {
			return ErrPlatformAgentUnavailable
		}
		if agent.Authorized {
			return ErrPlatformAgentConflict
		}
		insert := tx.Exec(`INSERT INTO zx_agent_access_requests (id, user_id, tenant_id, agent_id, source_tenant_id, reason)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, requestID, caller.UserID, caller.TenantID, agentID, source, reason)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected == 0 {
			return ErrPlatformAgentConflict
		}
		return nil
	})
	return requestID, err
}

const requestsQuery = `SELECT r.*, COALESCE(a.name, '') AS agent_name,
	EXISTS (SELECT 1 FROM zx_user_agent_grants g WHERE g.request_id = r.id) AS granted
	FROM zx_agent_access_requests r LEFT JOIN custom_agents a ON a.id = r.agent_id AND a.tenant_id = r.source_tenant_id`

func (s *PlatformAgents) Requests(ctx context.Context, admin bool, limit, offset int) ([]PlatformAgentAccessRequest, error) {
	caller, browser := BrowserCaller(ctx)
	if !browser || (!admin && caller.TenantID == 0) || (admin && !canManageAgentAccess(ctx, caller)) {
		return nil, ErrPlatformAgentForbidden
	}
	where := ""
	args := []any{}
	if !admin {
		where = " WHERE r.user_id = ? AND r.tenant_id = ?"
		args = append(args, caller.UserID, caller.TenantID)
	} else if !types.IsSystemAdminFromContext(ctx) {
		where = " WHERE r.tenant_id = ?"
		args = append(args, caller.TenantID)
	}
	list := []PlatformAgentAccessRequest{}
	err := s.query(ctx).Raw(requestsQuery+where+` ORDER BY (r.status = 'pending') DESC, r.created_at DESC, r.id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...).Scan(&list).Error
	return list, err
}

func (s *PlatformAgents) Review(ctx context.Context, requestID, status, note string) error {
	caller, err := tenantAdminCaller(ctx)
	if err != nil {
		return err
	}
	if status != "approved" && status != "rejected" {
		return ErrPlatformAgentConflict
	}
	return s.query(ctx).Transaction(func(tx *gorm.DB) error {
		var request PlatformAgentAccessRequest
		if err := tx.Raw("SELECT * FROM zx_agent_access_requests WHERE id = ?", requestID).Scan(&request).Error; err != nil {
			return err
		}
		if request.ID == "" {
			return ErrPlatformAgentUnavailable
		}
		if !types.IsSystemAdminFromContext(ctx) && request.TenantID != caller.TenantID {
			return ErrPlatformAgentForbidden
		}
		if status == "approved" {
			source, err := platformAgentID(tx, request.AgentID, true)
			if err != nil {
				return err
			}
			published, err := isPlatformAgentPublished(tx, source, request.AgentID)
			if err != nil {
				return err
			}
			if source != request.SourceTenantID || !published {
				return ErrPlatformAgentUnavailable
			}
		}
		update := tx.Exec(`UPDATE zx_agent_access_requests SET status = ?, reviewed_by = ?, reviewed_at = now(),
			review_note = ?, updated_at = now() WHERE id = ? AND status = 'pending'`, status, caller.UserID, note, requestID)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrPlatformAgentConflict
		}
		if status == "rejected" {
			return nil
		}
		return tx.Exec(`INSERT INTO zx_user_agent_grants (user_id, tenant_id, agent_id, source_tenant_id, request_id, granted_by)
			VALUES (?, ?, ?, ?, ?, ?)`, request.UserID, request.TenantID, request.AgentID, request.SourceTenantID, requestID, caller.UserID).Error
	})
}

func (s *PlatformAgents) Revoke(ctx context.Context, requestID string) error {
	caller, err := tenantAdminCaller(ctx)
	if err != nil {
		return err
	}
	return s.query(ctx).Transaction(func(tx *gorm.DB) error {
		var request PlatformAgentAccessRequest
		if err := tx.Raw("SELECT tenant_id, status FROM zx_agent_access_requests WHERE id = ? FOR UPDATE", requestID).Scan(&request).Error; err != nil {
			return err
		}
		if request.TenantID != 0 && !types.IsSystemAdminFromContext(ctx) && request.TenantID != caller.TenantID {
			return ErrPlatformAgentForbidden
		}
		if request.Status != "approved" {
			return ErrPlatformAgentUnavailable
		}
		return tx.Exec("DELETE FROM zx_user_agent_grants WHERE request_id = ?", requestID).Error
	})
}
