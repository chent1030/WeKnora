package zhixun_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/zhixun"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func platformTestStore(t *testing.T) (*zhixun.PlatformAgents, *gorm.DB, func(string)) {
	t.Helper()
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN for phase 4 PostgreSQL tests")
	}
	t.Setenv("ZHIXUN_POLICY_ENABLED", "true")
	cfg := &gorm.Config{Logger: logger.Discard}
	admin, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err)
	adminSQL, err := admin.DB()
	require.NoError(t, err)
	schema := "zx_agents_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, admin.Exec("CREATE SCHEMA "+schema).Error)
	t.Cleanup(func() {
		require.NoError(t, admin.Exec("DROP SCHEMA "+schema+" CASCADE").Error)
		require.NoError(t, adminSQL.Close())
	})
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		require.NoError(t, err)
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		dsn = u.String()
	} else {
		dsn += " search_path=" + schema
	}
	db, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.Exec(`CREATE TABLE tenants (id bigint PRIMARY KEY);
		CREATE TABLE users (id varchar(36) PRIMARY KEY);
		CREATE TABLE custom_agents (
			id varchar(36), tenant_id integer, name text NOT NULL, description text, avatar text,
			is_builtin boolean NOT NULL DEFAULT false, config jsonb NOT NULL DEFAULT '{}',
			deleted_at timestamptz, PRIMARY KEY (id, tenant_id));
		CREATE TABLE sessions (id text PRIMARY KEY, tenant_id bigint, user_id text, sandbox_config_tenant_id bigint);
		CREATE TABLE session_sandbox_assignments (session_id text PRIMARY KEY, config_tenant_id bigint);
		INSERT INTO tenants VALUES (1), (2), (3);
		INSERT INTO users VALUES ('admin'), ('manager'), ('viewer'), ('unscoped');
		INSERT INTO custom_agents (id, tenant_id, name, config) VALUES
			('agent', 1, '质量助手', '{"agent_mode":"smart-reasoning","system_prompt":"sample instruction","sandbox_config_id":"platform-sandbox"}'),
			('draft', 1, '草稿', '{}'), ('local', 2, '本地', '{}');
		INSERT INTO sessions VALUES ('platform-session', 2, 'manager', 1), ('local-session', 2, 'manager', 2);`).Error)
	migrate := func(filename string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "..", "migrations", "versioned", filename+".sql"))
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(data)).Error)
	}
	migrate("000138_zx_uaa.up")
	migrate("000139_zx_agent_access.up")
	migrate("000140_zx_role_agent_tenant_grants.up")
	require.NoError(t, db.Exec(`INSERT INTO zx_uaa_tenants VALUES ('', 1), ('tenant-a', 2), ('tenant-b', 3);
		INSERT INTO zx_user_roles VALUES ('manager', 2, 'quality', now()), ('unscoped', NULL, 'quality', now());`).Error)
	return zhixun.NewPlatformAgents(db), db, migrate
}

func platformTestCaller(agents *zhixun.PlatformAgents, user string, tenant uint64, admin bool) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{UserID: user, TenantID: tenant, Role: types.TenantRoleViewer})
	ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceWeb)
	ctx = context.WithValue(ctx, types.SystemAdminContextKey, admin)
	return zhixun.WithPlatformAgents(ctx, agents)
}

func TestZhixunPlatformAgentRoleScopeAndPublication(t *testing.T) {
	agents, db, _ := platformTestStore(t)
	admin := platformTestCaller(agents, "admin", 1, true)
	manager := platformTestCaller(agents, "manager", 2, false)
	otherTenant := platformTestCaller(agents, "manager", 3, false)
	viewer := platformTestCaller(agents, "viewer", 2, false)
	unscoped := platformTestCaller(agents, "unscoped", 2, false)
	require.NoError(t, agents.ChangeRoleGrant(admin, "agent", "quality", true))
	catalog, err := agents.Catalog(manager, false)
	require.NoError(t, err)
	require.Empty(t, catalog)
	_, err = agents.RequestAccess(viewer, "agent", "")
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentUnavailable)
	require.NoError(t, agents.Publish(admin, "agent", true))
	require.ErrorIs(t, agents.Publish(viewer, "draft", true), zhixun.ErrPlatformAgentForbidden)
	require.ErrorIs(t, agents.Publish(admin, "local", true), zhixun.ErrPlatformAgentUnavailable)
	require.ErrorIs(t, agents.ChangeRoleGrant(admin, "agent", "", false), zhixun.ErrPlatformAgentUnavailable)
	keys, err := agents.RoleGrants(admin, "agent")
	require.NoError(t, err)
	require.Equal(t, []string{"quality"}, keys)
	catalog, err = agents.Catalog(manager, false)
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.True(t, catalog[0].Authorized)
	require.Equal(t, "smart-reasoning", catalog[0].AgentMode)
	catalog, err = agents.Catalog(viewer, false)
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.False(t, catalog[0].Authorized)
	for _, ctx := range []context.Context{otherTenant, viewer, unscoped, types.WithTenantAPIKeyScope(manager, types.TenantAPIKeyScope{})} {
		_, handled, err := agents.Resolve(ctx, types.CallerFromContext(ctx).TenantID, "agent", 1)
		require.True(t, handled)
		require.ErrorIs(t, err, zhixun.ErrPlatformAgentUnavailable)
	}
	_, handled, err := agents.Resolve(manager, 2, "agent", 3)
	require.True(t, handled)
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentUnavailable)
	_, handled, err = agents.Resolve(manager, 3, "agent", 1)
	require.True(t, handled)
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentUnavailable)
	agent, handled, err := agents.Resolve(types.WithExecutionTenant(manager, 1), 2, "agent", 0)
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, "sample instruction", agent.Config.SystemPrompt)
	_, handled, err = agents.Resolve(manager, 2, "local", 2)
	require.NoError(t, err)
	require.False(t, handled)
	_, err = agents.RequestAccess(manager, "agent", "")
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentConflict)
	require.NoError(t, agents.Publish(admin, "agent", false))
	require.ErrorIs(t, zhixun.CheckPlatformQA(manager, "agent", 0), zhixun.ErrPlatformAgentUnavailable)
	require.NoError(t, agents.Publish(admin, "agent", true))
	require.NoError(t, db.Exec("UPDATE custom_agents SET deleted_at = now() WHERE id = 'agent'").Error)
	require.ErrorIs(t, zhixun.CheckPlatformQA(manager, "agent", 0), zhixun.ErrPlatformAgentUnavailable)
	t.Setenv("ZHIXUN_POLICY_ENABLED", "false")
	_, handled, err = agents.Resolve(manager, 2, "agent", 1)
	require.NoError(t, err)
	require.False(t, handled)
}

func TestZhixunPlatformAgentApprovalAndRevocation(t *testing.T) {
	agents, db, _ := platformTestStore(t)
	admin := platformTestCaller(agents, "admin", 1, true)
	viewer := platformTestCaller(agents, "viewer", 2, false)
	otherTenant := platformTestCaller(agents, "viewer", 3, false)
	require.NoError(t, agents.Publish(admin, "agent", true))
	id, err := agents.RequestAccess(viewer, "agent", "质量检查")
	require.NoError(t, err)
	_, err = agents.RequestAccess(viewer, "agent", "")
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentConflict)
	other, err := agents.RequestAccess(otherTenant, "agent", "")
	require.NoError(t, err)
	list, err := agents.Requests(viewer, false, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, id, list[0].ID)
	_, err = agents.Requests(viewer, true, 50, 0)
	require.ErrorIs(t, err, zhixun.ErrPlatformAgentForbidden)
	apiKey := types.WithTenantAPIKeyScope(admin, types.TenantAPIKeyScope{KeyID: 1})
	require.ErrorIs(t, agents.Review(apiKey, id, "approved", ""), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, agents.Publish(admin, "agent", false))
	require.ErrorIs(t, agents.Review(admin, id, "approved", ""), zhixun.ErrPlatformAgentUnavailable)
	require.NoError(t, agents.Publish(admin, "agent", true))

	start := make(chan struct{})
	results := make(chan error, 2)
	var reviewers sync.WaitGroup
	for range 2 {
		reviewers.Go(func() {
			<-start
			results <- agents.Review(admin, id, "approved", "通过")
		})
	}
	close(start)
	reviewers.Wait()
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, zhixun.ErrPlatformAgentConflict)
	require.NoError(t, zhixun.CheckPlatformQA(viewer, "agent", 1))
	require.ErrorIs(t, zhixun.CheckPlatformQA(otherTenant, "agent", 1), zhixun.ErrPlatformAgentUnavailable)
	require.NoError(t, agents.Review(admin, other, "rejected", "拒绝"))
	require.ErrorIs(t, agents.Revoke(viewer, id), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, agents.Revoke(admin, id))
	require.ErrorIs(t, zhixun.CheckPlatformQA(viewer, "agent", 1), zhixun.ErrPlatformAgentUnavailable)
	list, err = agents.Requests(viewer, false, 50, 0)
	require.NoError(t, err)
	require.Equal(t, "approved", list[0].Status)
	require.False(t, list[0].Granted)
	var grants int
	require.NoError(t, db.Raw("SELECT count(*) FROM zx_user_agent_grants").Scan(&grants).Error)
	require.Zero(t, grants)
	_, err = agents.RequestAccess(viewer, "agent", "重新申请")
	require.NoError(t, err)
}

func TestZhixunSandboxRechecksGrantAndProtectsNewConnections(t *testing.T) {
	agents, db, _ := platformTestStore(t)
	admin := platformTestCaller(agents, "admin", 1, true)
	manager := platformTestCaller(agents, "manager", 2, false)
	require.NoError(t, agents.Publish(admin, "agent", true))
	require.NoError(t, agents.ChangeRoleGrant(admin, "agent", "quality", true))
	agent, _, err := agents.Resolve(manager, 2, "agent", 1)
	require.NoError(t, err)
	turn := zhixun.WithQAAgent(types.WithExecutionTenant(manager, 1), agent)
	require.NoError(t, zhixun.CheckPlatformSandbox(turn, 1, "platform-sandbox"))
	require.ErrorIs(t, zhixun.CheckPlatformSandbox(turn, 1, "unrelated"), zhixun.ErrPlatformAgentForbidden)
	require.ErrorIs(t, zhixun.CheckPlatformSandbox(manager, 1, "platform-sandbox"), zhixun.ErrPlatformAgentForbidden)
	require.ErrorIs(t, zhixun.CheckInteractiveSandbox(manager, "platform-session", ""), zhixun.ErrPlatformAgentForbidden)
	require.ErrorIs(t, zhixun.CheckInteractiveSandbox(manager, "local-session", "agent"), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, zhixun.CheckInteractiveSandbox(manager, "local-session", "local"))
	require.NoError(t, db.Exec("INSERT INTO session_sandbox_assignments VALUES ('local-session', 1)").Error)
	require.ErrorIs(t, zhixun.CheckInteractiveSandbox(manager, "local-session", "local"), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, db.Exec("DELETE FROM zx_user_roles WHERE user_id = 'manager'").Error)
	require.ErrorIs(t, zhixun.CheckPlatformSandbox(turn, 1, "platform-sandbox"), zhixun.ErrPlatformAgentForbidden)
}

func TestZhixunPlatformAgentMigrationRollback(t *testing.T) {
	agents, db, migrate := platformTestStore(t)
	admin := platformTestCaller(agents, "admin", 1, true)
	require.NoError(t, agents.Publish(admin, "agent", true))
	migrate("000140_zx_role_agent_tenant_grants.down")
	migrate("000139_zx_agent_access.down")
	var removed bool
	require.NoError(t, db.Raw(`SELECT to_regclass('zx_role_agent_grants') IS NULL
		AND to_regclass('zx_agent_access_requests') IS NULL AND to_regclass('zx_user_agent_grants') IS NULL`).Scan(&removed).Error)
	require.True(t, removed)
	migrate("000139_zx_agent_access.up")
	migrate("000140_zx_role_agent_tenant_grants.up")
	catalog, err := agents.Catalog(admin, true)
	require.NoError(t, err)
	require.Len(t, catalog, 2)
	require.False(t, catalog[0].Published)
}

type phase4KBGrantLookup struct{ agent *types.CustomAgent }

func (lookup phase4KBGrantLookup) GetSharedAgentForTenant(context.Context, uint64, types.TenantRole, string, ...uint64) (*types.CustomAgent, error) {
	return lookup.agent, nil
}

func (phase4KBGrantLookup) TenantCanAccessKBViaSomeSharedAgent(context.Context, uint64, types.TenantRole, *types.KnowledgeBase) (bool, error) {
	return true, nil
}

func TestZhixunPlatformAgentKBReadAndQAScope(t *testing.T) {
	agents, db, _ := platformTestStore(t)
	admin := platformTestCaller(agents, "admin", 1, true)
	manager := platformTestCaller(agents, "manager", 2, false)
	require.NoError(t, db.Exec(`UPDATE custom_agents SET config = config || '{"kb_selection_mode":"selected","knowledge_bases":["platform-kb"]}'::jsonb WHERE id = 'agent'`).Error)
	require.NoError(t, agents.Publish(admin, "agent", true))
	require.NoError(t, agents.ChangeRoleGrant(admin, "agent", "quality", true))
	agent, _, err := agents.Resolve(manager, 2, "agent", 1)
	require.NoError(t, err)
	kb := &types.KnowledgeBase{ID: "platform-kb", TenantID: 1}
	request := access.KBRequest{Caller: types.CallerFromContext(manager), AgentID: "agent", AgentSourceTenantID: "1"}
	lookup := phase4KBGrantLookup{agent: agent}
	_, err = access.ResolveKB(manager, request, kb, types.OrgRoleViewer, nil, lookup)
	require.ErrorIs(t, err, access.ErrForbidden)
	_, err = access.ResolveKB(manager, access.KBRequest{Caller: request.Caller}, kb, types.OrgRoleViewer, nil, lookup)
	require.ErrorIs(t, err, access.ErrForbidden)
	_, err = access.ResolveKB(manager, request, kb, types.OrgRoleEditor, nil, lookup)
	require.ErrorIs(t, err, access.ErrForbidden)
	qa := access.WithSharedAgent(manager, agent)
	require.True(t, access.HasKBGrant(qa, "platform-kb", 1, types.OrgRoleViewer))
	require.False(t, access.HasKBGrant(qa, "other-kb", 1, types.OrgRoleViewer))
	require.False(t, access.HasKBGrant(qa, "platform-kb", 1, types.OrgRoleEditor))
	adminRequest := access.KBRequest{Caller: types.CallerFromContext(admin)}
	_, err = access.ResolveKB(admin, adminRequest, kb, types.OrgRoleViewer, nil, nil)
	require.NoError(t, err)
}

func TestTenantPlatformAgentManagement(t *testing.T) {
	t.Setenv("ZHIXUN_UAA_ENABLED", "false")
	agents, db, migrate := platformTestStore(t)
	system := platformTestCaller(agents, "admin", 1, true)
	admin := types.WithCaller(platformTestCaller(agents, "admin", 2, false), types.Caller{
		UserID: "admin", TenantID: 2, Role: types.TenantRoleAdmin,
	})
	memberA := platformTestCaller(agents, "manager", 2, false)
	memberB := platformTestCaller(agents, "other", 3, false)

	migrate("000140_zx_role_agent_tenant_grants.down")
	require.NoError(t, db.Exec(`INSERT INTO zx_role_agent_grants (source_tenant_id, agent_id, role_key)
        VALUES (1, 'agent', ''), (1, 'agent', 'legacy');
        INSERT INTO users VALUES ('other');
		INSERT INTO zx_user_roles (user_id, tenant_id, role_key, synced_at) VALUES
            ('other', 3, 'quality', now()), ('other', 3, 'legacy', now())`).Error)
	migrate("000140_zx_role_agent_tenant_grants.up")
	catalog, err := agents.Catalog(memberB, false)
	require.NoError(t, err)
	require.Len(t, catalog, 1)
	require.True(t, catalog[0].Authorized)
	require.NoError(t, agents.ChangeRoleGrant(system, "agent", "legacy", false))

	require.ErrorIs(t, agents.ChangeTenantRoleGrant(memberA, "agent", "quality", true), zhixun.ErrPlatformAgentForbidden)
	require.ErrorIs(t, agents.ChangeTenantRoleGrant(admin, "draft", "quality", true), zhixun.ErrPlatformAgentUnavailable)
	require.NoError(t, agents.ChangeTenantRoleGrant(admin, "agent", "quality", true))
	roles, err := agents.TenantRoles(admin)
	require.NoError(t, err)
	require.Equal(t, []zhixun.TenantRole{{Key: "quality"}}, roles)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"key":"viewer","display_name":"Viewer"},{"key":"auditor","display_name":"Auditor"}]}`))
	}))
	defer server.Close()
	t.Setenv("ZHIXUN_UAA_ENABLED", "true")
	t.Setenv("ZHIXUN_UAA_ISSUER", server.URL)
	t.Setenv("ZHIXUN_UAA_CLIENT_ID", "tenant-role-test")
	t.Setenv("ZHIXUN_UAA_CLIENT_SECRET", "test-secret")
	roles, err = agents.TenantRoles(admin)
	require.NoError(t, err)
	require.Equal(t, []zhixun.TenantRole{
		{Key: "auditor", DisplayName: "Auditor"},
		{Key: "viewer", DisplayName: "Viewer"},
		{Key: "quality"},
	}, roles)
	assignments, err := agents.TenantCatalog(admin)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	require.Equal(t, []string{"quality"}, assignments[0].RoleGrants)
	keys, err := agents.TenantRoleGrants(admin, "agent")
	require.NoError(t, err)
	require.Equal(t, []string{"quality"}, keys)
	catalog, err = agents.Catalog(memberA, false)
	require.NoError(t, err)
	require.True(t, catalog[0].Authorized)
	catalog, err = agents.Catalog(memberB, false)
	require.NoError(t, err)
	require.False(t, catalog[0].Authorized)

	foreign, err := agents.RequestAccess(memberB, "agent", "")
	require.NoError(t, err)
	local, err := agents.RequestAccess(platformTestCaller(agents, "viewer", 2, false), "agent", "")
	require.NoError(t, err)
	queue, err := agents.Requests(admin, true, 20, 0)
	require.NoError(t, err)
	require.Len(t, queue, 1)
	require.Equal(t, local, queue[0].ID)
	require.ErrorIs(t, agents.Review(admin, foreign, "approved", ""), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, agents.Review(admin, local, "approved", ""))
	require.NoError(t, agents.Review(system, foreign, "approved", ""))
	require.ErrorIs(t, agents.Revoke(admin, foreign), zhixun.ErrPlatformAgentForbidden)
	require.NoError(t, agents.Revoke(admin, local))

	require.NoError(t, agents.Publish(system, "agent", false))
	assignments, err = agents.TenantCatalog(admin)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	require.Equal(t, "agent", assignments[0].ID)
	require.False(t, assignments[0].Published)
	require.Equal(t, []string{"quality"}, assignments[0].RoleGrants)
	require.NoError(t, agents.ChangeTenantRoleGrant(admin, "agent", "quality", false))
	assignments, err = agents.TenantCatalog(admin)
	require.NoError(t, err)
	require.Empty(t, assignments)
}
