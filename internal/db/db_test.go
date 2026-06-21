package db

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/require"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestSplitSQL(t *testing.T) {
	sqlText := `-- comment
CREATE TABLE a (id INT);

CREATE TABLE b (id INT);
/* another comment */
INSERT INTO a VALUES (1);`
	parts := splitSQL(sqlText)
	if len(parts) != 3 {
		t.Fatalf("expected 3 statements, got %d: %#v", len(parts), parts)
	}
}

func TestApplyMigrations(t *testing.T) {
	ctx := context.Background()

	mysqlC, err := mysql.Run(ctx, "mysql:8.0.36",
		mysql.WithDatabase("task_manager"),
		mysql.WithUsername("root"),
		mysql.WithPassword("root"),
	)
	require.NoError(t, err)
	defer func() { _ = tc.TerminateContainer(mysqlC) }()

	dsn, err := mysqlC.ConnectionString(ctx, "parseTime=true&charset=utf8mb4&loc=Local&multiStatements=true")
	require.NoError(t, err)

	database, err := sql.Open("mysql", dsn)
	require.NoError(t, err)
	defer database.Close()
	require.Eventually(t, func() bool { return database.Ping() == nil }, 30*time.Second, 500*time.Millisecond)

	dir := t.TempDir()
	content := []byte(`-- one
CREATE TABLE migration_check (id INT PRIMARY KEY, name VARCHAR(32));
INSERT INTO migration_check(id, name) VALUES (1, 'ok');`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "001_test.sql"), content, 0o600))
	require.NoError(t, ApplyMigrations(ctx, database, dir))

	var count int
	require.NoError(t, database.QueryRowContext(ctx, `SELECT COUNT(*) FROM migration_check`).Scan(&count))
	require.Equal(t, 1, count)

	repeatableDir := t.TempDir()
	repeatable := []byte(`
CREATE TABLE IF NOT EXISTS repeatable_indexes (id INT PRIMARY KEY, name VARCHAR(32));
CREATE INDEX idx_repeatable_indexes_name ON repeatable_indexes(name);`)
	require.NoError(t, os.WriteFile(filepath.Join(repeatableDir, "001_repeatable.sql"), repeatable, 0o600))
	require.NoError(t, ApplyMigrations(ctx, database, repeatableDir))
	require.NoError(t, ApplyMigrations(ctx, database, repeatableDir))

	err = ApplyMigrations(ctx, database, filepath.Join(dir, "missing"))
	require.Error(t, err)
}
