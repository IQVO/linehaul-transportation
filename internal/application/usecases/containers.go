package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/views"
	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// OpenContainerCommand is the input of OpenContainer.
type OpenContainerCommand struct {
	NodeID                   string
	Kind                     string
	DestinationStationNodeID string
}

// OpenContainer opens an empty container at a sortation center for one delivery
// station (ADR 0021). The node's sort plan of today, in the node's time zone,
// must have an entry for the station.
func (s *Service) OpenContainer(ctx context.Context, cmd OpenContainerCommand) (views.Container, error) {
	var out views.Container
	err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) {
		c, err := container.Open(s.IDs.NewContainerID(), cmd.NodeID, container.Kind(cmd.Kind), cmd.DestinationStationNodeID)
		if err != nil {
			return nil, err
		}
		if err := s.requireSortPlanEntry(ctx, cmd.NodeID, cmd.DestinationStationNodeID); err != nil {
			return nil, err
		}
		out = views.FromContainer(c)
		return nil, s.Containers.Save(ctx, c)
	})
	if err != nil {
		return views.Container{}, err
	}
	return out, nil
}

// requireSortPlanEntry refuses a station that today's plan of the node does not
// serve.
func (s *Service) requireSortPlanEntry(ctx context.Context, nodeID, stationNodeID string) error {
	node, err := s.Nodes.Get(ctx, nodeID)
	if err != nil {
		return fmt.Errorf("node %s: %w", nodeID, err)
	}
	if err := sortplan.CheckNode(node); err != nil {
		return err
	}
	loc, err := time.LoadLocation(node.Timezone)
	if err != nil || node.Timezone == "" {
		return shared.Invalid("node %s has no usable time zone", node.ID)
	}
	date := s.Clock.Now().In(loc).Format(time.DateOnly)
	plan, err := s.SortPlans.Get(ctx, nodeID, date)
	if err != nil && !isNotFound(err) {
		return err
	}
	if err == nil {
		if _, ok := plan.EntryFor(stationNodeID); ok {
			return nil
		}
	}
	return fmt.Errorf("%w: node %s, station %s on %s", container.ErrNoSortPlanEntry, nodeID, stationNodeID, date)
}

// withContainer loads a container, lets step change it and saves it, in one
// unit of work, when its version moved.
func (s *Service) withContainer(ctx context.Context, id string, step func(context.Context, *container.Container) ([]shared.Event, error)) (views.Container, error) {
	var out views.Container
	err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) {
		c, err := s.Containers.Get(ctx, container.ID(id))
		if err != nil {
			return nil, err
		}
		v := c.Version()
		evs, err := step(ctx, c)
		if err != nil {
			return nil, err
		}
		if c.Version() != v {
			if err := s.Containers.Save(ctx, c); err != nil {
				return nil, err
			}
		}
		out = views.FromContainer(c)
		return evs, nil
	})
	if err != nil {
		return views.Container{}, err
	}
	return out, nil
}

// AddPackageToContainer scans a package into an OPEN container. Scanning it
// again changes nothing. A package of unknown destination is accepted.
func (s *Service) AddPackageToContainer(ctx context.Context, containerID, trackingNumber string) (views.Container, error) {
	return s.withContainer(ctx, containerID, func(ctx context.Context, c *container.Container) ([]shared.Event, error) {
		other, err := s.Containers.FindActiveByTracking(ctx, trackingNumber)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		otherContained := err == nil && other != c.ID()
		_, err = s.Loads.FindActiveByTracking(ctx, trackingNumber)
		if err != nil && !isNotFound(err) {
			return nil, err
		}
		_, err = c.AddPackage(trackingNumber, otherContained, err == nil)
		return nil, err
	})
}

// CloseContainer closes an OPEN container with its manifest; a CLOSED container
// is returned unchanged.
func (s *Service) CloseContainer(ctx context.Context, containerID string) (views.Container, error) {
	return s.withContainer(ctx, containerID, func(_ context.Context, c *container.Container) ([]shared.Event, error) {
		if c.State() == container.StateClosed {
			return nil, nil
		}
		return c.Close(s.Clock.Now())
	})
}

// GetContainer returns a container with its manifest.
func (s *Service) GetContainer(ctx context.Context, containerID string) (views.Container, error) {
	c, err := s.Containers.Get(ctx, container.ID(containerID))
	if err != nil {
		return views.Container{}, err
	}
	return views.FromContainer(c), nil
}
