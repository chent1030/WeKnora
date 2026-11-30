package zhixun

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// PlatformSource decides whether a resource owner is reserved for platform QA.
func PlatformSource(ctx context.Context, tenantID uint64) (bool, error) {
	if tenantID == 0 {
		return false, nil
	}
	platform, err := PlatformAgentsFromContext(ctx).Tenant(ctx)
	return platform != 0 && platform == tenantID, err
}

func PlatformAdmin(ctx context.Context) bool {
	_, browser := BrowserCaller(ctx)
	return browser && types.IsSystemAdminFromContext(ctx)
}

func CheckPlatformQA(ctx context.Context, agentID string, source uint64) error {
	agents := PlatformAgentsFromContext(ctx)
	caller := types.CallerFromContext(ctx)
	if source != 0 && source == caller.TenantID && PlatformAdmin(ctx) {
		return nil
	}
	_, _, err := agents.Resolve(ctx, caller.TenantID, agentID, source)
	return err
}

type platformExecutionKey struct{}

// WithQAAgent records the server-resolved agent for checking sandbox reuse.
func WithQAAgent(ctx context.Context, agent *types.CustomAgent) context.Context {
	if agent == nil || !PlatformAgentsFromContext(ctx).Enabled() {
		return ctx
	}
	return context.WithValue(ctx, platformExecutionKey{}, agent.ID)
}

func CheckPlatformSandbox(ctx context.Context, source uint64, configID string) error {
	platform, err := PlatformSource(ctx, source)
	if err != nil {
		return ErrPlatformAgentForbidden
	}
	if !platform {
		return nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == source && PlatformAdmin(ctx) {
		return nil
	}
	agentID, _ := ctx.Value(platformExecutionKey{}).(string)
	agent, _, err := PlatformAgentsFromContext(ctx).Resolve(ctx, caller.TenantID, agentID, source)
	if err != nil || agent == nil || agent.Config.SandboxConfigID != configID {
		return ErrPlatformAgentForbidden
	}
	return nil
}

// CheckInteractiveSandbox keeps platform sandboxes behind the QA path. Old
// connections already past the handshake keep their existing lifetime.
func CheckInteractiveSandbox(ctx context.Context, sessionID, candidateAgentID string) error {
	agents := PlatformAgentsFromContext(ctx)
	platform, err := agents.Tenant(ctx)
	if err != nil {
		return ErrPlatformAgentForbidden
	}
	caller := types.CallerFromContext(ctx)
	if platform == 0 || (caller.TenantID == platform && PlatformAdmin(ctx)) {
		return nil
	}
	var platformSandbox bool
	err = agents.query(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM sessions s LEFT JOIN session_sandbox_assignments a ON a.session_id = s.id
		WHERE s.id = ? AND s.tenant_id = ? AND s.user_id = ?
		AND COALESCE(NULLIF(a.config_tenant_id, 0), NULLIF(s.sandbox_config_tenant_id, 0), s.tenant_id) = ?
	) OR EXISTS (SELECT 1 FROM custom_agents WHERE id = ? AND tenant_id = ? AND deleted_at IS NULL AND NOT is_builtin)`,
		sessionID, caller.TenantID, caller.UserID, platform, candidateAgentID, platform).Scan(&platformSandbox).Error
	if err != nil || platformSandbox {
		return ErrPlatformAgentForbidden
	}
	return nil
}
