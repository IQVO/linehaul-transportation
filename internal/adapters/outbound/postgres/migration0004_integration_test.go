//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/source/file" // file:// migrations

	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/testing/pgtest"
)

// TestMigration0004IndexesTheScheduledDeparturesOfALane proves ADR 0018: the
// lane-closure scan (lane_id, state, departs_at) has its index, and going down
// drops it.
func TestMigration0004IndexesTheScheduledDeparturesOfALane(t *testing.T) {
	ctx := context.Background()
	url := pgtest.EmptyURL(t)
	m, err := migrate.New("file://migrations", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(4); err != nil {
		t.Fatalf("up to 4: %v", err)
	}
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	indexDef := func() string {
		var def string
		_ = pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE tablename = 'departures' AND indexname = 'idx_departures_lane_state_departs'`).Scan(&def)
		return def
	}
	if def := indexDef(); !strings.Contains(def, "(lane_id, state, departs_at)") {
		t.Fatalf("index after up = %q", def)
	}
	if err := m.Migrate(3); err != nil {
		t.Fatalf("down to 3: %v", err)
	}
	if def := indexDef(); def != "" {
		t.Fatalf("index after down = %q", def)
	}
}
