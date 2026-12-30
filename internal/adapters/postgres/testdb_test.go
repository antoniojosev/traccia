//go:build integration

package postgres_test

import (
	"context"
	"os"
	"testing"

	"github.com/antoniojosev/traccia/internal/adapters/postgres"
	"github.com/antoniojosev/traccia/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

// setupTestPool connects to a throwaway Postgres instance and applies the
// real migration file (not a hand-maintained copy of it), so these tests
// exercise the exact SQL that ships. Point TRACCIA_TEST_DATABASE_URL at a
// disposable database — `make test-integration` starts one for you.
func setupTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv("TRACCIA_TEST_DATABASE_URL")
	if url == "" {
		url = "postgres://traccia:traccia@localhost:5433/traccia_test?sslmode=disable"
	}

	ctx := context.Background()
	pool, err := postgres.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connecting to test postgres at %s: %v (run `make test-integration` to provision one)", url, err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("pinging test postgres: %v (run `make test-integration` to provision one)", err)
	}

	resetSchema(t, ctx, pool)
	t.Cleanup(pool.Close)
	return pool
}

func resetSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()

	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("resetting schema: %v", err)
	}
	if _, err := postgres.Migrate(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("applying migrations: %v", err)
	}
}
