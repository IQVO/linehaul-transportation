package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/views"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// LoadContainer loads a CLOSED container whole onto an OPEN load (ADR 0021):
// every package or none, booked at once on a LINEHAUL or AIR departure. A
// container already on the load changes nothing.
func (s *Service) LoadContainer(ctx context.Context, loadID, containerID string) (views.Load, error) {
	loaded := 0
	v, err := s.withLoad(ctx, loadID, func(ctx context.Context, l *load.Load, d *departure.Departure) ([]shared.Event, []shared.Event, error) {
		loaded = 0 // a retried unit starts over
		if l.HasContainer(containerID) {
			return nil, nil, nil
		}
		c, err := s.Containers.Get(ctx, container.ID(containerID))
		if err != nil {
			return nil, nil, fmt.Errorf("container %s: %w", containerID, err)
		}
		route, err := s.routeFor(ctx, c, l, d)
		if err != nil {
			return nil, nil, err
		}
		if err := c.CheckRoute(route); err != nil {
			return nil, nil, err
		}
		devs, err := s.putOnLoad(ctx, c, l, d)
		if err != nil {
			return nil, nil, err
		}
		cevs, err := c.MarkLoaded(route, s.Clock.Now())
		if err != nil {
			return nil, nil, err
		}
		loaded = len(c.TrackingNumbers())
		return cevs, devs, s.Containers.Save(ctx, c)
	})
	if err != nil {
		return views.Load{}, err
	}
	if loaded > 0 {
		s.sortMetrics().PackagesLoaded(ctx, viaContainer, loaded)
	}
	return v, nil
}

// putOnLoad adds the manifest to the load and books it on the departure.
func (s *Service) putOnLoad(ctx context.Context, c *container.Container, l *load.Load, d *departure.Departure) ([]shared.Event, error) {
	manifest := c.TrackingNumbers()
	otherActive := false
	for _, tn := range manifest {
		other, err := s.Loads.FindActiveByTracking(ctx, tn)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		otherActive = otherActive || (err == nil && other != l.ID())
	}
	if _, err := l.AddContainer(string(c.ID()), manifest, otherActive, d.State()); err != nil {
		return nil, err
	}
	if l.Kind() == departure.KindPickup {
		return nil, nil
	}
	return d.BookN(len(manifest), s.Clock.Now())
}

// routeFor describes the load's trip, with the departure that the origin node's
// sort plan of the departure's local date names for the container's station.
// The plan is read only when the trip does not end at the station.
func (s *Service) routeFor(ctx context.Context, c *container.Container, l *load.Load, d *departure.Departure) (container.Route, error) {
	sn := d.Snapshot()
	r := container.Route{LoadID: l.ID(), DepartureID: sn.ID, OriginNodeID: sn.OriginNodeID, DestinationNodeID: sn.DestinationNodeID}
	if c.NodeID() != sn.OriginNodeID || c.StationNodeID() == sn.DestinationNodeID {
		return r, nil
	}
	node, err := s.Nodes.Get(ctx, sn.OriginNodeID)
	if err != nil {
		return r, fmt.Errorf("node %s: %w", sn.OriginNodeID, err)
	}
	loc, err := time.LoadLocation(node.Timezone)
	if err != nil || node.Timezone == "" {
		return r, shared.Invalid("node %s has no usable time zone", node.ID)
	}
	plan, err := s.SortPlans.Get(ctx, node.ID, sn.DepartsAt.In(loc).Format(time.DateOnly))
	if isNotFound(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if e, ok := plan.EntryFor(c.StationNodeID()); ok {
		r.PlannedDepartureID = e.DepartureID
	}
	return r, nil
}
