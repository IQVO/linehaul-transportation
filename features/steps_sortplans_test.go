package features_test

import (
	"fmt"
	"time"

	"github.com/cucumber/godog"

	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/sortplan"
)

// sortDate is the local date of bddNow at the nodes.
const sortDate = "2026-10-23"

func registerSortPlanSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^a sortation center "([^"]*)"$`, w.sortationCenter)
	sc.Step(`^a delivery station "([^"]*)"$`, w.deliveryStation)
	sc.Step(`^a line-haul departure "([^"]*)" today from "([^"]*)" to "([^"]*)"$`, w.linehaulToday)
	sc.Step(`^the planner publishes the sort plan of "([^"]*)" sending "([^"]*)" to departure "([^"]*)"$`, w.publishSortPlan)
	sc.Step(`^the sort plan of "([^"]*)" is at revision (\d+) and sends "([^"]*)" to departure "([^"]*)"$`, w.sortPlanIs)
	sc.Step(`^there is no sort plan of "([^"]*)"$`, w.noSortPlan)
}

func (w *world) saveNode(id string, t network.NodeType) error {
	return w.store.Nodes().Save(w.ctx(), network.NodeView{ID: id, Type: t, Operator: network.OperatorNetwork, Timezone: nodeZone, Status: network.StatusActive})
}

func (w *world) sortationCenter(id string) error { return w.saveNode(id, network.SortationCenter) }

func (w *world) deliveryStation(id string) error { return w.saveNode(id, network.DeliveryStation) }

func (w *world) linehaulToday(id, from, to string) error {
	return w.linehaulWithRoom(id, from, to, 10)
}

func (w *world) linehaulWithRoom(id, from, to string, capacity int) error {
	at := bddNow.Add(time.Hour)
	d, _, err := departure.Schedule(departure.Spec{
		ID: departure.ID(id), LaneID: "lane-" + id, Kind: departure.KindLinehaul, OriginNodeID: from, DestinationNodeID: to,
		OriginType: network.SortationCenter, DestinationType: network.DeliveryStation,
		CutoffAt: at, DepartsAt: at, ArrivesAt: at.Add(time.Hour), CapacityPackages: capacity,
	}, true, bddNow)
	if err != nil {
		return err
	}
	return w.store.Departures().Save(w.ctx(), d)
}

func (w *world) publishSortPlan(node, station, dep string) error {
	w.run(func() error {
		_, _, err := w.svc.PublishSortPlan(w.ctx(), usecases.PublishSortPlanCommand{
			NodeID: node, Date: sortDate,
			Entries: []sortplan.Entry{{StationNodeID: station, DepartureID: departure.ID(dep), SortPosition: "A-1"}},
		})
		return err
	})
	return nil
}

func (w *world) sortPlanIs(node string, revision int64, station, dep string) error {
	v, err := w.svc.GetSortPlan(w.ctx(), node, sortDate)
	if err != nil {
		return err
	}
	if v.Revision != revision || len(v.Entries) != 1 || v.Entries[0].DestinationStationNodeID != station || v.Entries[0].DepartureID != dep {
		return fmt.Errorf("sort plan = %+v", v)
	}
	return nil
}

func (w *world) noSortPlan(node string) error {
	if v, err := w.svc.GetSortPlan(w.ctx(), node, sortDate); err == nil {
		return fmt.Errorf("unexpected sort plan %+v", v)
	}
	return nil
}
