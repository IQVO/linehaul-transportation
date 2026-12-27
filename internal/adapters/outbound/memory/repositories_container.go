package memory

import (
	"context"
	"slices"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
)

// ContainerRepository is the in-memory ports.ContainerRepository.
type ContainerRepository struct{ s *Store }

// Get returns the container, or ports.ErrNotFound.
func (r *ContainerRepository) Get(ctx context.Context, id container.ID) (*container.Container, error) {
	defer r.s.enter(ctx)()
	sn, ok := r.s.data.containers[id]
	if !ok {
		return nil, ports.ErrNotFound
	}
	return container.Restore(sn)
}

// FindActiveByTracking returns the container holding the tracking number, or
// ports.ErrNotFound. Only an OPEN or CLOSED container is active.
func (r *ContainerRepository) FindActiveByTracking(ctx context.Context, trackingNumber string) (container.ID, error) {
	defer r.s.enter(ctx)()
	for id, sn := range r.s.data.containers {
		if sn.State.Active() && slices.Contains(sn.TrackingNumbers, trackingNumber) {
			return id, nil
		}
	}
	return "", ports.ErrNotFound
}

// Save persists the container under the optimistic lock and the one-active-
// container-per-package rule.
func (r *ContainerRepository) Save(ctx context.Context, c *container.Container) error {
	defer r.s.enter(ctx)()
	sn := c.Snapshot()
	if r.s.data.containers[sn.ID].Version != sn.Version-1 {
		return ports.ErrConcurrentUpdate
	}
	for id, other := range r.s.data.containers {
		for _, tn := range sn.TrackingNumbers {
			if id != sn.ID && sn.State.Active() && other.State.Active() && slices.Contains(other.TrackingNumbers, tn) {
				return container.ErrPackageAlreadyContained
			}
		}
	}
	r.s.data.containers[sn.ID] = sn
	return nil
}
