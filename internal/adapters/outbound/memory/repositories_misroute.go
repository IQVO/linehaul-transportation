package memory

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

// MisrouteRepository is the in-memory ports.MisrouteRepository.
type MisrouteRepository struct{ s *Store }

// Get returns the misroute, or ports.ErrNotFound.
func (r *MisrouteRepository) Get(ctx context.Context, id misroute.ID) (misroute.Misroute, error) {
	defer r.s.enter(ctx)()
	m, ok := r.s.data.misroutes[id]
	if !ok {
		return misroute.Misroute{}, ports.ErrNotFound
	}
	return m, nil
}

// Save inserts the misroute.
func (r *MisrouteRepository) Save(ctx context.Context, m misroute.Misroute) error {
	defer r.s.enter(ctx)()
	if _, ok := r.s.data.misroutes[m.ID]; ok {
		return ports.ErrConcurrentUpdate
	}
	r.s.data.misroutes[m.ID] = m
	return nil
}
