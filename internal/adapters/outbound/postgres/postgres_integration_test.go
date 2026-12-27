//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/source/file" // file:// migrations
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/linehaul-transportation/internal/adapters/kafka/wire"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/postgres"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/repocontract"
	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/testing/pgtest"
)

// newFixture wires every Postgres adapter over one fresh database.
func newFixture(pool *pgxpool.Pool) repocontract.Fixture {
	return repocontract.Fixture{
		Departures: postgres.NewDepartureRepo(pool), Schedules: postgres.NewScheduleRepo(pool), Loads: postgres.NewLoadRepo(pool),
		Nodes: postgres.NewNodeViewRepo(pool), Lanes: postgres.NewLaneViewRepo(pool), Volumes: postgres.NewVolumeRepo(pool),
		Destinations: postgres.NewPackageDestinationRepo(pool),
		SortPlans:    postgres.NewSortPlanRepo(pool),
		Containers:   postgres.NewContainerRepo(pool),
		Misroutes:    postgres.NewMisrouteRepo(pool),
		Inbox:        postgres.NewProcessedEventRepo(pool),
		Outbox:       postgres.NewEventOutbox(postgres.NewOutboxRepo(pool), wire.Encoder{NewID: uuid.NewString}),
		UoW:          postgres.NewUnitOfWork(pool),
		OutboxCount: func() (int, error) {
			var n int
			err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events`).Scan(&n)
			return n, err
		},
	}
}

// TestRepositoryContract runs the SAME contract the in-memory doubles pass.
func TestRepositoryContract(t *testing.T) {
	repocontract.Run(t, func(t *testing.T) repocontract.Fixture { return newFixture(pgtest.NewPool(t)) })
}

// TestMigrationsGoUpDownUp proves the schema can be rolled back and re-applied.
func TestMigrationsGoUpDownUp(t *testing.T) {
	url := pgtest.URL(t)
	if err := postgres.RunMigrations(url); err != nil {
		t.Fatalf("up (no-op on a migrated database): %v", err)
	}
	if err := postgres.RevertMigrations(url); err != nil {
		t.Fatalf("down: %v", err)
	}
	pool, err := postgres.NewPool(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	var tables int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name <> 'schema_migrations'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if tables != 0 {
		t.Fatalf("%d tables left after down", tables)
	}
	if err := postgres.RunMigrations(url); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestMigration0003BackfillsFailedRows proves ADR 0017: a row FAILED before the
// migration gets failed_on = departure_id (no reason, no time), a BOOKED row
// gets nothing, and going down drops the columns and the index.
func TestMigration0003BackfillsFailedRows(t *testing.T) {
	ctx := context.Background()
	url := pgtest.EmptyURL(t)
	m, err := migrate.New("file://migrations", url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(2); err != nil {
		t.Fatalf("up to 2: %v", err)
	}
	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, r := range []struct{ id, booked, state string }{{"asg-f", "", "FAILED"}, {"asg-b", "dep-1", "BOOKED"}} {
		var booked *string
		if r.booked != "" {
			booked = &r.booked
		}
		if _, err := pool.Exec(ctx, `INSERT INTO expected_volumes (assignment_id, order_id, group_no, node_id, departure_id, release_no, booked_on, state, version)
			VALUES ($1, 'ord-1', 1, 'n-fc', 'dep-1', 1, $2, $3, 1)`, r.id, booked, r.state); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Migrate(3); err != nil {
		t.Fatalf("up to 3: %v", err)
	}
	var failedOn, reason *string
	var failedAt *string
	if err := pool.QueryRow(ctx, `SELECT failed_on, failed_reason, failed_at::text FROM expected_volumes WHERE assignment_id = 'asg-f'`).Scan(&failedOn, &reason, &failedAt); err != nil {
		t.Fatal(err)
	}
	if failedOn == nil || *failedOn != "dep-1" || reason != nil || failedAt != nil {
		t.Fatalf("backfill = %v %v %v", failedOn, reason, failedAt)
	}
	if err := pool.QueryRow(ctx, `SELECT failed_on FROM expected_volumes WHERE assignment_id = 'asg-b'`).Scan(&failedOn); err != nil || failedOn != nil {
		t.Fatalf("a BOOKED row has no failure: %v %v", failedOn, err)
	}
	// the backfilled row is listed first by the repository, with the planned departure as failedOn
	got, err := postgres.NewVolumeRepo(pool).ListFailedByNode(ctx, "n-fc", 10)
	if err != nil || len(got) != 1 || got[0].FailedOn() != "dep-1" || !got[0].FailedAt().IsZero() {
		t.Fatalf("list = %v %v", got, err)
	}
	if err := m.Migrate(2); err != nil {
		t.Fatalf("down to 2: %v", err)
	}
	var cols int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'expected_volumes' AND column_name LIKE 'failed_%'`).Scan(&cols); err != nil || cols != 0 {
		t.Fatalf("columns after down = %d %v", cols, err)
	}
}

// TestConcurrentRetriesSeatARowOnce races two units of work that re-seat the
// same FAILED row: the version compare-and-swap lets exactly one win.
func TestConcurrentRetriesSeatARowOnce(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	repo := postgres.NewVolumeRepo(pool)
	v := repocontract.NewVolume(t, "asg-1", "n-fc", "dep-1")
	if _, err := v.Fail("dep-1", "DEPARTURE_FULL", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Save(ctx, v); err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 2)
	var start sync.WaitGroup
	start.Add(1)
	for _, to := range []string{"dep-2", "dep-3"} {
		mine, err := repo.Get(ctx, "asg-1") // both read version 1 before either saves
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			start.Wait()
			if _, err := mine.Rebook(mine.FailedOn(), departure.ID(to), time.Now()); err != nil {
				errs <- err
				return
			}
			errs <- repo.Save(ctx, mine)
		}()
	}
	start.Done()
	wins := 0
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			wins++
		case !errors.Is(err, ports.ErrConcurrentUpdate):
			t.Fatalf("loser err = %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("wins = %d, want exactly 1", wins)
	}
}
