package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
)

// ContainerRepo is the Postgres ports.ContainerRepository.
type ContainerRepo struct{ pool *pgxpool.Pool }

// NewContainerRepo constructs a ContainerRepo over pool.
func NewContainerRepo(pool *pgxpool.Pool) *ContainerRepo { return &ContainerRepo{pool: pool} }

const containerActiveTrackingKey = "container_packages_active_tracking_key"

// Get implements ports.ContainerRepository.
func (r *ContainerRepo) Get(ctx context.Context, id container.ID) (*container.Container, error) {
	q := queryFor(ctx, r.pool)
	sn := container.Snapshot{ID: id}
	var (
		kind, state string
		closedAt    *time.Time
	)
	err := q.QueryRow(ctx, `SELECT node_id, kind, station_node_id, state, closed_at, version FROM containers WHERE id = $1`, string(id)).
		Scan(&sn.NodeID, &kind, &sn.StationNodeID, &state, &closedAt, &sn.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("container %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read container %s: %w", id, err)
	}
	sn.Kind, sn.State, sn.ClosedAt = container.Kind(kind), container.State(state), fromNull(closedAt)
	rows, err := q.Query(ctx, `SELECT tracking_number FROM container_packages WHERE container_id = $1 ORDER BY position`, string(id))
	if err != nil {
		return nil, fmt.Errorf("read packages of container %s: %w", id, err)
	}
	if sn.TrackingNumbers, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, fmt.Errorf("read packages of container %s: %w", id, err)
	}
	return container.Restore(sn)
}

// FindActiveByTracking implements ports.ContainerRepository.
func (r *ContainerRepo) FindActiveByTracking(ctx context.Context, trackingNumber string) (container.ID, error) {
	var id string
	err := queryFor(ctx, r.pool).QueryRow(ctx, `SELECT container_id FROM container_packages WHERE tracking_number = $1 AND active`, trackingNumber).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("tracking number %s in an active container: %w", trackingNumber, ports.ErrNotFound)
	}
	return container.ID(id), err
}

// Save implements ports.ContainerRepository.
func (r *ContainerRepo) Save(ctx context.Context, c *container.Container) error {
	s := c.Snapshot()
	return inTx(ctx, r.pool, func(q querier) error {
		if err := saveContainerRow(ctx, q, s); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM container_packages WHERE container_id = $1`, string(s.ID)); err != nil {
			return fmt.Errorf("replace packages of container %s: %w", s.ID, err)
		}
		_, err := q.Exec(ctx, `INSERT INTO container_packages (container_id, position, tracking_number, active)
			SELECT $1, t.ord - 1, t.tn, $3 FROM unnest($2::text[]) WITH ORDINALITY AS t(tn, ord)`,
			string(s.ID), s.TrackingNumbers, s.State.Active())
		if violatedConstraint(err) == containerActiveTrackingKey {
			return fmt.Errorf("container %s: %w", s.ID, container.ErrPackageAlreadyContained)
		}
		if err != nil {
			return fmt.Errorf("insert packages of container %s: %w", s.ID, err)
		}
		return nil
	})
}

func saveContainerRow(ctx context.Context, q querier, s container.Snapshot) error {
	query := `UPDATE containers SET node_id = $2, kind = $3, station_node_id = $4, state = $5, closed_at = $6, version = $7
		WHERE id = $1 AND version = $7 - 1`
	if s.Version == 1 {
		query = `INSERT INTO containers (id, node_id, kind, station_node_id, state, closed_at, version)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (id) DO NOTHING`
	}
	tag, err := q.Exec(ctx, query, string(s.ID), s.NodeID, string(s.Kind), s.StationNodeID, string(s.State), nullTime(s.ClosedAt), s.Version)
	if err != nil {
		return fmt.Errorf("save container %s: %w", s.ID, err)
	}
	return concurrent(tag.RowsAffected())
}
