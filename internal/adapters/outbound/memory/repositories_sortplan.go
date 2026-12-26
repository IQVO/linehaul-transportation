package memory

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// SortPlanRepository is the in-memory ports.SortPlanRepository.
type SortPlanRepository struct{ s *Store }

type sortPlanKey struct{ nodeID, date string }

// Get returns the plan, or ports.ErrNotFound.
func (r *SortPlanRepository) Get(ctx context.Context, nodeID, date string) (*sortplan.Plan, error) {
	defer r.s.enter(ctx)()
	sn, ok := r.s.data.sortPlans[sortPlanKey{nodeID, date}]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return sortplan.Restore(sn)
}

// Save persists the plan under the optimistic lock.
func (r *SortPlanRepository) Save(ctx context.Context, p *sortplan.Plan) error {
	defer r.s.enter(ctx)()
	sn := p.Snapshot()
	key := sortPlanKey{sn.NodeID, sn.Date}
	if r.s.data.sortPlans[key].Revision != sn.Revision-1 {
		return ports.ErrConcurrentUpdate
	}
	r.s.data.sortPlans[key] = sn
	return nil
}
