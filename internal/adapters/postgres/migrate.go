package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationLock serializes concurrent boots (e.g. a rolling deploy).
const migrationLock = 7_202_612_300

// preRunner maps the migrations that shipped before this runner existed to
// a table each one creates. Installations of that era have the tables but no
// record of them, so they're adopted instead of re-run.
var preRunner = map[string]string{
	"0001_init.sql":        "events",
	"0002_plugin_kv.sql":   "plugin_kv",
	"0003_admin_users.sql": "admin_users",
}

// Migrate applies every pending .sql file in name order, each in its own
// transaction together with its record in schema_migrations. It returns the
// names it applied.
func Migrate(ctx context.Context, pool *pgxpool.Pool, files fs.FS) ([]string, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); err != nil {
		return nil, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrationLock)

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			name       TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`); err != nil {
		return nil, err
	}

	var applied []string
	for _, name := range names {
		ran, err := applyMigration(ctx, conn.Conn(), files, name)
		if err != nil {
			return applied, fmt.Errorf("migration %s: %w", name, err)
		}
		if ran {
			applied = append(applied, name)
		}
	}
	return applied, nil
}

func applyMigration(ctx context.Context, conn *pgx.Conn, files fs.FS, name string) (bool, error) {
	var done bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE name = $1)`, name).Scan(&done); err != nil {
		return false, err
	}
	if done {
		return false, nil
	}

	adopt := false
	if table, ok := preRunner[name]; ok {
		if err := conn.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&adopt); err != nil {
			return false, err
		}
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	if !adopt {
		sql, err := fs.ReadFile(files, name)
		if err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, name); err != nil {
		return false, err
	}
	return !adopt, tx.Commit(ctx)
}
