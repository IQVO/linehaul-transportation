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

// TestMigration0005AddsPackageDestinations proves ADR 0021: the read model is a
// new table (nothing is backfilled) and going down drops only it.
func TestMigration0005AddsPackageDestinations(t *testing.T) {
	ctx := context.Background()
	url := pgtest.EmptyURL(t)
	m, err := migrate.New("file://migrations", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(5); err != nil {
		t.Fatalf("up to 5: %v", err)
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
	if !exists("package_destinations") {
		t.Fatal("package_destinations is missing after up")
	}
	if err := m.Migrate(4); err != nil {
		t.Fatalf("down to 4: %v", err)
	}
	if exists("package_destinations") || !exists("expected_volumes") {
		t.Fatal("down must drop package_destinations and only it")
	}
}
