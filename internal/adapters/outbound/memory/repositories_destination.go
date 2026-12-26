package memory

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
)

// PackageDestinationRepository is the in-memory ports.PackageDestinations.
type PackageDestinationRepository struct{ s *Store }

// Get returns the station of the package, or ports.ErrNotFound.
func (r *PackageDestinationRepository) Get(ctx context.Context, tn string) (string, error) {
	defer r.s.enter(ctx)()
	station, ok := r.s.data.destinations[tn]
	if !ok {
		return "", ports.ErrNotFound
	}
	return station, nil
}

// Save inserts or replaces the station of the package.
func (r *PackageDestinationRepository) Save(ctx context.Context, tn, station string) error {
	defer r.s.enter(ctx)()
	r.s.data.destinations[tn] = station
	return nil
}

// Delete forgets the package.
func (r *PackageDestinationRepository) Delete(ctx context.Context, tn string) error {
	defer r.s.enter(ctx)()
	delete(r.s.data.destinations, tn)
	return nil
}
