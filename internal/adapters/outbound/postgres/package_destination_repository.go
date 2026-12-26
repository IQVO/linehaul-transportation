package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
)

// PackageDestinationRepo is the Postgres ports.PackageDestinations.
type PackageDestinationRepo struct{ pool *pgxpool.Pool }

// NewPackageDestinationRepo constructs a PackageDestinationRepo over pool.
func NewPackageDestinationRepo(pool *pgxpool.Pool) *PackageDestinationRepo {
	return &PackageDestinationRepo{pool: pool}
}

// Get implements ports.PackageDestinations.
func (r *PackageDestinationRepo) Get(ctx context.Context, trackingNumber string) (string, error) {
	var station string
	err := queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT station_node_id FROM package_destinations WHERE tracking_number = $1`, trackingNumber).Scan(&station)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("package destination: %w", ports.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("read package destination: %w", err)
	}
	return station, nil
}

// Save implements ports.PackageDestinations.
func (r *PackageDestinationRepo) Save(ctx context.Context, trackingNumber, stationNodeID string) error {
	_, err := queryFor(ctx, r.pool).Exec(ctx, `INSERT INTO package_destinations (tracking_number, station_node_id) VALUES ($1, $2)
		ON CONFLICT (tracking_number) DO UPDATE SET station_node_id = EXCLUDED.station_node_id`, trackingNumber, stationNodeID)
	if err != nil {
		return fmt.Errorf("save package destination: %w", err)
	}
	return nil
}

// Delete implements ports.PackageDestinations.
func (r *PackageDestinationRepo) Delete(ctx context.Context, trackingNumber string) error {
	if _, err := queryFor(ctx, r.pool).Exec(ctx, `DELETE FROM package_destinations WHERE tracking_number = $1`, trackingNumber); err != nil {
		return fmt.Errorf("delete package destination: %w", err)
	}
	return nil
}
