package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

// MisrouteRepo is the Postgres ports.MisrouteRepository.
type MisrouteRepo struct{ pool *pgxpool.Pool }

// NewMisrouteRepo constructs a MisrouteRepo over pool.
func NewMisrouteRepo(pool *pgxpool.Pool) *MisrouteRepo { return &MisrouteRepo{pool: pool} }

// Get implements ports.MisrouteRepository.
func (r *MisrouteRepo) Get(ctx context.Context, id misroute.ID) (misroute.Misroute, error) {
	m := misroute.Misroute{ID: id}
	s := &m.Scan
	err := queryFor(ctx, r.pool).QueryRow(ctx, `SELECT tracking_number, node_id, station_node_id, container_id, container_station_node_id,
		load_id, departure_id, departure_destination_node_id, planned_departure_id, detected_at FROM misroutes WHERE id = $1`, string(id)).
		Scan(&s.TrackingNumber, &s.NodeID, &s.StationNodeID, &s.ContainerID, &s.ContainerStationNodeID,
			&s.LoadID, &s.DepartureID, &s.DepartureDestinationNodeID, &s.PlannedDepartureID, &m.DetectedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return misroute.Misroute{}, fmt.Errorf("misroute %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return misroute.Misroute{}, fmt.Errorf("read misroute %s: %w", id, err)
	}
	m.DetectedAt = m.DetectedAt.UTC()
	return m, nil
}

// Save implements ports.MisrouteRepository.
func (r *MisrouteRepo) Save(ctx context.Context, m misroute.Misroute) error {
	s := m.Scan
	tag, err := queryFor(ctx, r.pool).Exec(ctx, `INSERT INTO misroutes (id, tracking_number, node_id, station_node_id, container_id,
		container_station_node_id, load_id, departure_id, departure_destination_node_id, planned_departure_id, detected_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT (id) DO NOTHING`,
		string(m.ID), s.TrackingNumber, s.NodeID, s.StationNodeID, string(s.ContainerID), s.ContainerStationNodeID,
		string(s.LoadID), string(s.DepartureID), s.DepartureDestinationNodeID, string(s.PlannedDepartureID), m.DetectedAt)
	if err != nil {
		return fmt.Errorf("save misroute %s: %w", m.ID, err)
	}
	return concurrent(tag.RowsAffected())
}
