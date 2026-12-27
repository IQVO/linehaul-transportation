//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/source/file" // file:// migrations

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/testing/pgtest"
)

// TestMigration0007AddsContainers proves ADR 0021: containers are
// new tables and going down drops only them.
func TestMigration0007AddsContainers(t *testing.T) {
	ctx := context.Background()
	url := pgtest.EmptyURL(t)
	m, err := migrate.New("file://migrations", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(7); err != nil {
		t.Fatalf("up to 7: %v", err)
	}
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exists := func(table string) bool {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !exists("containers") || !exists("container_packages") {
		t.Fatal("the container tables are missing after up")
	}
	if err := m.Migrate(6); err != nil {
		t.Fatalf("down to 6: %v", err)
	}
	if exists("containers") || exists("container_packages") || !exists("sort_plans") {
		t.Fatal("down must drop the container tables and only them")
	}
}
