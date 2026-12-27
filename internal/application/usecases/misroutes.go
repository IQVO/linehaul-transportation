package usecases

import (
	"context"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// The two ways a package is put onto a load, as metric values.
const (
	viaDirect    = "direct"
	viaContainer = "container"
)

// noSortMetrics is the SortMetrics of a Deps without one.
type noSortMetrics struct{}

func (noSortMetrics) Misrouted(context.Context, string)           {}
func (noSortMetrics) PackagesLoaded(context.Context, string, int) {}
func (noSortMetrics) UnknownDestination(context.Context)          {}

func (d Deps) sortMetrics() ports.SortMetrics {
	if d.SortMetrics != nil {
		return d.SortMetrics
	}
	return noSortMetrics{}
}

// recordMisroute saves the refused scan and returns its event, inside the unit
// of work of the refused command.
func (s *Service) recordMisroute(ctx context.Context, r *misroute.RefusalError) ([]shared.Event, error) {
	m, evs := misroute.Record(s.IDs.NewMisrouteID(), r.Scan, s.Clock.Now())
	return evs, s.Misroutes.Save(ctx, m)
}

func (s *Service) countMisroute(ctx context.Context, r *misroute.RefusalError) {
	via := viaDirect
	if r.Scan.ContainerID != "" {
		via = viaContainer
	}
	s.sortMetrics().Misrouted(ctx, via)
}

// countDirectScan counts a package added to a load on its own.
func (s *Service) countDirectScan(ctx context.Context, unknown bool) {
	s.sortMetrics().PackagesLoaded(ctx, viaDirect, 1)
	if unknown {
		s.sortMetrics().UnknownDestination(ctx)
	}
}

// stationOf returns the delivery station of a package, "" when it is unknown.
func (s *Service) stationOf(ctx context.Context, trackingNumber string) (string, error) {
	station, err := s.Destinations.Get(ctx, trackingNumber)
	if isNotFound(err) {
		return "", nil
	}
	return station, err
}

// checkDirectScan refuses a package scanned onto a load that the sort plan of
// the origin node, on the departure's local date, does not send it to. Without
// such a plan nothing is checked. unknown reports a package that a plan could
// not check because its station is not known.
func (s *Service) checkDirectScan(ctx context.Context, l *load.Load, d *departure.Departure, trackingNumber string) (unknown bool, err error) {
	sn := d.Snapshot()
	node, err := s.Nodes.Get(ctx, sn.OriginNodeID)
	if err != nil {
		return false, ignoreNotFound(err)
	}
	loc, err := time.LoadLocation(node.Timezone)
	if err != nil || node.Timezone == "" {
		return false, nil // no plan can be published for such a node
	}
	plan, err := s.SortPlans.Get(ctx, node.ID, sn.DepartsAt.In(loc).Format(time.DateOnly))
	if err != nil {
		return false, ignoreNotFound(err)
	}
	station, err := s.stationOf(ctx, trackingNumber)
	if err != nil || station == "" {
		return err == nil, err
	}
	scan := misroute.Scan{
		TrackingNumber: trackingNumber, NodeID: node.ID, StationNodeID: station,
		LoadID: l.ID(), DepartureID: sn.ID, DepartureDestinationNodeID: sn.DestinationNodeID,
	}
	if e, ok := plan.EntryFor(station); ok {
		scan.PlannedDepartureID = e.DepartureID
	}
	return false, scan.CheckLoad()
}

func ignoreNotFound(err error) error {
	if isNotFound(err) {
		return nil
	}
	return err
}
