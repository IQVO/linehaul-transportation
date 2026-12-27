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

// TestMigration0009AddsMisroutes proves ADR 0021: the table exists after up and
// is gone after down.
func TestMigration0009AddsMisroutes(t *testing.T) {
	ctx := context.Background()
	url := pgtest.EmptyURL(t)
	m, err := migrate.New("file://migrations", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(9); err != nil {
		t.Fatalf("up to 9: %v", err)
	}
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exists := func() (found bool) {
		if err := pool.QueryRow(ctx, `SELECT to_regclass('misroutes') IS NOT NULL`).Scan(&found); err != nil {
			t.Fatal(err)
		}
		return found
	}
	if !exists() {
		t.Fatal("no misroutes table after up")
	}
	if err := m.Migrate(8); err != nil {
		t.Fatalf("down to 8: %v", err)
	}
	if exists() {
		t.Fatal("misroutes table left after down")
	}
}
