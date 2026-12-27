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

// TestMigration0008AllowsLoadedContainers proves ADR 0021: LOADED is allowed
// after up, and going down drops loaded containers and narrows the check again.
func TestMigration0008AllowsLoadedContainers(t *testing.T) {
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
	insert := func(id, state string) error {
		_, err := pool.Exec(ctx, `INSERT INTO containers (id, node_id, kind, station_node_id, state, version)
			VALUES ($1, 'n', 'BAG', 's', $2, 1)`, id, state)
		return err
	}
	if insert("c-0", "LOADED") == nil {
		t.Fatal("version 7 must refuse LOADED")
	}
	if err := m.Migrate(8); err != nil {
		t.Fatalf("up to 8: %v", err)
	}
	if err := insert("c-1", "LOADED"); err != nil {
		t.Fatalf("LOADED after up: %v", err)
	}
	if insert("c-2", "SENT") == nil {
		t.Fatal("an unknown state must still be refused")
	}
	if err := insert("c-3", "OPEN"); err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(7); err != nil {
		t.Fatalf("down to 7: %v", err)
	}
	var rows int
	var table bool
	if err := pool.QueryRow(ctx, `SELECT count(*), to_regclass('load_containers') IS NOT NULL FROM containers`).Scan(&rows, &table); err != nil {
		t.Fatal(err)
	}
	if rows != 1 || table || insert("c-4", "LOADED") == nil {
		t.Fatalf("down: %d containers, load_containers %v", rows, table)
	}
}
