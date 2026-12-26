package usecases_test

import (
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// sortWorld is a sortation center with two line-haul departures today.
func sortWorld(e *env) {
	e.node("n-sc", network.SortationCenter, network.OperatorNetwork, network.StatusActive)
	for _, id := range []string{"dep-1", "dep-2"} {
		d, _, err := departure.Schedule(departure.Spec{
			ID: departure.ID(id), LaneID: "lane-1", Kind: departure.KindLinehaul, OriginNodeID: "n-sc", DestinationNodeID: "n-ds",
			OriginType: network.SortationCenter, DestinationType: network.DeliveryStation,
			CutoffAt: t0.Add(time.Hour), DepartsAt: t0.Add(time.Hour), ArrivesAt: t0.Add(2 * time.Hour), CapacityPackages: 5,
		}, true, t0)
		e.must(err)
		e.must(e.store.Departures().Save(e.ctx, d))
	}
}

func publishPlan(e *env, dep departure.ID) error {
	_, _, err := e.svc.PublishSortPlan(e.ctx, usecases.PublishSortPlanCommand{
		NodeID: "n-sc", Date: "2026-10-23",
		Entries: []sortplan.Entry{{StationNodeID: "n-ds", DepartureID: dep, SortPosition: "A"}},
	})
	return err
}

func TestPublishSortPlanRevisionsAndRefusals(t *testing.T) {
	e := newEnv(t)
	sortWorld(e)
	cmd := usecases.PublishSortPlanCommand{NodeID: "n-sc", Date: "2026-10-23", Entries: []sortplan.Entry{{StationNodeID: "n-ds", DepartureID: "dep-1", SortPosition: "A"}}}
	v, created, err := e.svc.PublishSortPlan(e.ctx, cmd)
	if err != nil || !created || v.Revision != 1 || v.Entries[0].DepartureState != "SCHEDULED" {
		t.Fatalf("first: %+v %v %v", v, created, err)
	}
	if v, created, err = e.svc.PublishSortPlan(e.ctx, cmd); err != nil || created || v.Revision != 1 || len(e.outbox.Events()) != 1 {
		t.Fatalf("same again: %+v %v %v", v, created, err)
	}
	_, err = e.svc.CancelDeparture(e.ctx, "dep-1", "planner")
	e.must(err)
	if got, err := e.svc.GetSortPlan(e.ctx, "n-sc", "2026-10-23"); err != nil || got.Entries[0].DepartureState != "CANCELLED" {
		t.Fatalf("a stale plan shows the departure state: %+v %v", got, err)
	}
	wantErr(t, "cancelled departure", publishPlan(e, "dep-1"), departure.ErrDepartureClosed)
	wantErr(t, "unknown departure", publishPlan(e, "dep-9"), ports.ErrNotFound)
	if v, _, err = e.svc.PublishSortPlan(e.ctx, usecases.PublishSortPlanCommand{NodeID: "n-sc", Date: "2026-10-23", Entries: []sortplan.Entry{}}); err != nil || v.Revision != 2 || v.Entries == nil {
		t.Fatalf("clear: %+v %v", v, err)
	}
	for label, c := range map[string]struct {
		cmd  usecases.PublishSortPlanCommand
		want error
	}{
		"no entries":   {usecases.PublishSortPlanCommand{NodeID: "n-sc", Date: "2026-10-23"}, shared.ErrValidation},
		"bad date":     {usecases.PublishSortPlanCommand{NodeID: "n-sc", Date: "today", Entries: []sortplan.Entry{}}, shared.ErrValidation},
		"bad entry":    {usecases.PublishSortPlanCommand{NodeID: "n-sc", Date: "2026-10-23", Entries: []sortplan.Entry{{}}}, shared.ErrValidation},
		"unknown node": {usecases.PublishSortPlanCommand{NodeID: "n-x", Date: "2026-10-23", Entries: []sortplan.Entry{}}, ports.ErrNotFound},
	} {
		_, _, err := e.svc.PublishSortPlan(e.ctx, c.cmd)
		wantErr(t, label, err, c.want)
	}
	_, err = e.svc.GetSortPlan(e.ctx, "n-sc", "2026-10-30")
	wantErr(t, "no plan", err, ports.ErrNotFound)
	_, err = e.svc.GetSortPlan(e.ctx, "n-sc", "x")
	wantErr(t, "bad key", err, shared.ErrValidation)
}
