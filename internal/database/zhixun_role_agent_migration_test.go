package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestZhixunTenantRoleGrantMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run PostgreSQL migration tests")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	tx, err := db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()

	_, err = tx.Exec(`CREATE SCHEMA zx_role_agent_migration_fixture;
        SET LOCAL search_path = zx_role_agent_migration_fixture;
        CREATE TABLE tenants (id bigint PRIMARY KEY);
        CREATE TABLE users (id varchar(36) PRIMARY KEY);
        CREATE TABLE custom_agents (id varchar(36), tenant_id bigint, PRIMARY KEY (id, tenant_id));
        INSERT INTO tenants VALUES (1), (2), (3);
        INSERT INTO custom_agents VALUES ('agent', 1)`)
	require.NoError(t, err)
	migrate := func(filename string) {
		t.Helper()
		script, err := os.ReadFile(filepath.Join(sqliteRepoRoot(t), "migrations", "versioned", filename))
		require.NoError(t, err)
		_, err = tx.Exec(string(script))
		require.NoError(t, err)
	}
	migrate("000139_zx_agent_access.up.sql")
	_, err = tx.Exec(`INSERT INTO zx_role_agent_grants (source_tenant_id, agent_id, role_key)
        VALUES (1, 'agent', ''), (1, 'agent', 'quality')`)
	require.NoError(t, err)
	migrate("000140_zx_role_agent_tenant_grants.up.sql")
	var count int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM zx_role_agent_grants WHERE tenant_id = 0").Scan(&count))
	require.Equal(t, 2, count)

	result, err := tx.Exec(`INSERT INTO zx_role_agent_grants (tenant_id, source_tenant_id, agent_id, role_key)
        VALUES (2, 1, 'agent', 'quality'), (3, 1, 'agent', 'quality'), (2, 1, 'agent', 'quality')
        ON CONFLICT (tenant_id, source_tenant_id, agent_id, role_key) DO NOTHING`)
	require.NoError(t, err)
	inserted, err := result.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 2, inserted)

	migrate("000140_zx_role_agent_tenant_grants.down.sql")
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM zx_role_agent_grants").Scan(&count))
	require.Equal(t, 2, count)
	result, err = tx.Exec(`INSERT INTO zx_role_agent_grants (source_tenant_id, agent_id, role_key)
        VALUES (1, 'agent', 'quality') ON CONFLICT (source_tenant_id, agent_id, role_key) DO NOTHING`)
	require.NoError(t, err)
	inserted, err = result.RowsAffected()
	require.NoError(t, err)
	require.Zero(t, inserted)
}
