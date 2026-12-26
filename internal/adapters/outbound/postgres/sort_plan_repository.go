package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// SortPlanRepo is the Postgres ports.SortPlanRepository.
type SortPlanRepo struct{ pool *pgxpool.Pool }

// NewSortPlanRepo constructs a SortPlanRepo over pool.
func NewSortPlanRepo(pool *pgxpool.Pool) *SortPlanRepo { return &SortPlanRepo{pool: pool} }

// sortEntryJSON is the stored shape of one entry.
type sortEntryJSON struct {
	Station   string `json:"destinationStationNodeId"`
	Departure string `json:"departureId"`
	Position  string `json:"sortPosition"`
}

// Get implements ports.SortPlanRepository.
func (r *SortPlanRepo) Get(ctx context.Context, nodeID, date string) (*sortplan.Plan, error) {
	sn := sortplan.Snapshot{NodeID: nodeID, Date: date}
	var raw []byte
	err := queryFor(ctx, r.pool).QueryRow(ctx,
		`SELECT revision, entries FROM sort_plans WHERE node_id = $1 AND plan_date = $2`, nodeID, date).Scan(&sn.Revision, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("sort plan %s %s: %w", nodeID, date, ports.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read sort plan: %w", err)
	}
	var entries []sortEntryJSON
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("decode sort plan %s %s: %w", nodeID, date, err)
	}
	for _, e := range entries {
		sn.Entries = append(sn.Entries, sortplan.Entry{StationNodeID: e.Station, DepartureID: departure.ID(e.Departure), SortPosition: e.Position})
	}
	return sortplan.Restore(sn)
}

// Save implements ports.SortPlanRepository.
func (r *SortPlanRepo) Save(ctx context.Context, p *sortplan.Plan) error {
	sn := p.Snapshot()
	entries := make([]sortEntryJSON, len(sn.Entries))
	for i, e := range sn.Entries {
		entries[i] = sortEntryJSON{Station: e.StationNodeID, Departure: string(e.DepartureID), Position: e.SortPosition}
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return fmt.Errorf("encode sort plan %s %s: %w", sn.NodeID, sn.Date, err)
	}
	query := `UPDATE sort_plans SET revision = $3, entries = $4 WHERE node_id = $1 AND plan_date = $2 AND revision = $3 - 1`
	if sn.Revision == 1 {
		query = `INSERT INTO sort_plans (node_id, plan_date, revision, entries) VALUES ($1, $2, $3, $4)
			ON CONFLICT (node_id, plan_date) DO NOTHING`
	}
	tag, err := queryFor(ctx, r.pool).Exec(ctx, query, sn.NodeID, sn.Date, sn.Revision, raw)
	if err != nil {
		return fmt.Errorf("save sort plan %s %s: %w", sn.NodeID, sn.Date, err)
	}
	return concurrent(tag.RowsAffected())
}
