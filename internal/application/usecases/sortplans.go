package usecases

import (
	"context"
	"fmt"

	"github.com/claudioed/linehaul-transportation/internal/application/views"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// PublishSortPlanCommand is the input of PublishSortPlan.
type PublishSortPlanCommand struct {
	NodeID  string
	Date    string
	Entries []sortplan.Entry
}

// PublishSortPlan publishes or replaces the sort plan of a sortation center
// for one local date (ADR 0021). It reports whether the plan was created. The
// same entries again change nothing.
func (s *Service) PublishSortPlan(ctx context.Context, cmd PublishSortPlanCommand) (views.SortPlan, bool, error) {
	if err := sortplan.ValidateKey(cmd.NodeID, cmd.Date); err != nil {
		return views.SortPlan{}, false, err
	}
	if cmd.Entries == nil {
		return views.SortPlan{}, false, shared.Invalid("entries is required (an empty array clears the plan)")
	}
	if err := sortplan.ValidateEntries(cmd.Entries); err != nil {
		return views.SortPlan{}, false, err
	}
	var out views.SortPlan
	created := false
	err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) {
		if err := s.checkSortPlan(ctx, cmd); err != nil {
			return nil, err
		}
		p, err := s.SortPlans.Get(ctx, cmd.NodeID, cmd.Date)
		var evs []shared.Event
		switch {
		case isNotFound(err):
			p, evs, err = sortplan.Publish(cmd.NodeID, cmd.Date, cmd.Entries, s.Clock.Now())
			created = true
		case err == nil:
			evs, err = p.Replace(cmd.Entries, s.Clock.Now())
		}
		if err != nil {
			return nil, err
		}
		if len(evs) > 0 {
			if err := s.SortPlans.Save(ctx, p); err != nil {
				return nil, err
			}
		}
		out, err = s.sortPlanView(ctx, p)
		return evs, err
	})
	if err != nil {
		return views.SortPlan{}, false, err
	}
	return out, created, nil
}

// checkSortPlan refuses a node that is not a sortation center and any
// departure the plan may not use.
func (s *Service) checkSortPlan(ctx context.Context, cmd PublishSortPlanCommand) error {
	node, err := s.Nodes.Get(ctx, cmd.NodeID)
	if err != nil {
		return fmt.Errorf("node %s: %w", cmd.NodeID, err)
	}
	if err := sortplan.CheckNode(node); err != nil {
		return err
	}
	for _, e := range cmd.Entries {
		d, err := s.Departures.Get(ctx, e.DepartureID)
		if err != nil {
			return fmt.Errorf("departure %s: %w", e.DepartureID, err)
		}
		if err := sortplan.CheckDeparture(node, cmd.Date, d); err != nil {
			return err
		}
	}
	return nil
}

// GetSortPlan returns the plan of a node and date with the current state of
// each of its departures.
func (s *Service) GetSortPlan(ctx context.Context, nodeID, date string) (views.SortPlan, error) {
	if err := sortplan.ValidateKey(nodeID, date); err != nil {
		return views.SortPlan{}, err
	}
	p, err := s.SortPlans.Get(ctx, nodeID, date)
	if err != nil {
		return views.SortPlan{}, err
	}
	return s.sortPlanView(ctx, p)
}

func (s *Service) sortPlanView(ctx context.Context, p *sortplan.Plan) (views.SortPlan, error) {
	sn := p.Snapshot()
	out := views.SortPlan{NodeID: sn.NodeID, Date: sn.Date, Revision: sn.Revision, Entries: make([]views.SortPlanEntry, 0, len(sn.Entries))}
	for _, e := range sn.Entries {
		d, err := s.Departures.Get(ctx, e.DepartureID)
		if err != nil {
			return views.SortPlan{}, fmt.Errorf("departure %s: %w", e.DepartureID, err)
		}
		out.Entries = append(out.Entries, views.SortPlanEntry{
			DestinationStationNodeID: e.StationNodeID, DepartureID: string(e.DepartureID), SortPosition: e.SortPosition,
			DepartureState: string(d.State()),
		})
	}
	return out, nil
}
