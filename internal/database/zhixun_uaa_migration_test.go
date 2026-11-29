package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestZhixunUAAPostgresMigration(t *testing.T) {
	dsn := os.Getenv("WEKNORA_MIGRATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set WEKNORA_MIGRATION_TEST_POSTGRES_DSN to run PostgreSQL migration tests")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.Begin()
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback() })
	_, err = tx.Exec(`CREATE SCHEMA zx_uaa_migration_fixture;
		SET LOCAL search_path = zx_uaa_migration_fixture;
		CREATE TABLE tenants (id bigint PRIMARY KEY);
		CREATE TABLE users (id varchar(36) PRIMARY KEY);
		INSERT INTO tenants VALUES (1);
		INSERT INTO users VALUES ('local'), ('external')`)
	require.NoError(t, err)
	run := func(direction string) {
		t.Helper()
		file := filepath.Join(sqliteRepoRoot(t), "migrations", "versioned", "000138_zx_uaa."+direction+".sql")
		script, err := os.ReadFile(file)
		require.NoError(t, err)
		_, err = tx.Exec(string(script))
		require.NoError(t, err)
	}
	run("up")
	_, err = tx.Exec(`INSERT INTO zx_external_identities VALUES ('uaa','subject','external','tid',now(),now());
		INSERT INTO zx_uaa_tenants VALUES ('tid', 1);
		INSERT INTO zx_user_roles VALUES ('external', 1, 'quality', now());
		DELETE FROM users WHERE id = 'external'`)
	require.NoError(t, err)
	var identities, roles int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM zx_external_identities").Scan(&identities))
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM zx_user_roles").Scan(&roles))
	require.Zero(t, identities)
	require.Zero(t, roles)
	run("down")
	var removed bool
	require.NoError(t, tx.QueryRow(`SELECT to_regclass('zx_external_identities') IS NULL
		AND to_regclass('zx_uaa_tenants') IS NULL AND to_regclass('zx_user_roles') IS NULL`).Scan(&removed))
	require.True(t, removed)
	run("up")
	var preserved int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM users WHERE id = 'local'").Scan(&preserved))
	require.Equal(t, 1, preserved)
}
