package usecases_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/repository"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/volume"
)

// departureOnLane saves a SCHEDULED departure of lane from n-fc whose cutoff
// and departure are `in` after t0.
func (e *env) departureOnLane(id, lane string, kind departure.Kind, in time.Duration, capacity int) *departure.Departure {
	e.t.Helper()
	d, _, err := departure.Schedule(departure.Spec{
		ID: departure.ID(id), LaneID: lane, Kind: kind, OriginNodeID: "n-fc", DestinationNodeID: "n-sc",
		OriginType: network.FulfillmentCenter, DestinationType: network.SortationCenter,
		CutoffAt: t0.Add(in), DepartsAt: t0.Add(in), ArrivesAt: t0.Add(in + 2*time.Hour), CapacityPackages: capacity,
	}, true, t0)
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, d))
	return d
}

// closedLaneWorld: lane-1 carries two future SCHEDULED departures (one booked by
// asg-1), one that already left its cutoff and departure time, one departed and
// one cancelled by a planner; lane-2 from the same origin has a pickup with room.
func (e *env) closedLaneWorld() {
	e.t.Helper()
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	e.lane("lane-2", "n-fc", "n-sc", network.ModeGround, true)
	e.departureOnLane("dep-past", "lane-1", departure.KindPickup, time.Hour, 5)
	e.departureOnLane("dep-gone", "lane-1", departure.KindLinehaul, time.Hour, 5)
	gone := e.departure("dep-gone")
	e.must(gone.Close())
	e.must(e.store.Departures().Save(e.ctx, gone))
	_, err := gone.RecordDeparture(t0.Add(time.Hour))
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, gone))
	e.departureOnLane("dep-planner", "lane-1", departure.KindPickup, 5*time.Hour, 5)
	planner := e.departure("dep-planner")
	_, err = planner.Cancel("planner", t0)
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, planner))
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-2", "lane-1", departure.KindLinehaul, 4*time.Hour, 5)
	e.departureOnLane("dep-other", "lane-2", departure.KindPickup, 6*time.Hour, 5)
	e.lock("asg-1", "n-fc", "dep-1")
	e.clock.Set(t0.Add(2 * time.Hour))
}

func TestClosedLaneCancelsItsFutureScheduledDeparturesAndRebooks(t *testing.T) {
	e := newEnv(t)
	e.closedLaneWorld()
	mark := len(e.outbox.Events())
	e.must(e.svc.HandleLaneClosed(e.ctx, "evt-close", usecases.LaneInput{LaneID: "lane-1"}))
	for id, want := range map[string]departure.State{
		"dep-1": departure.StateCancelled, "dep-2": departure.StateCancelled,
		"dep-past": departure.StateScheduled, "dep-gone": departure.StateDeparted,
		"dep-planner": departure.StateCancelled, "dep-other": departure.StateScheduled,
	} {
		if got := e.departure(id).State(); got != want {
			t.Errorf("%s: state %s, want %s", id, got, want)
		}
	}
	cancelled := map[departure.ID]string{}
	moved := []volume.BookingMoved{}
	for _, ev := range e.outbox.Events()[mark:] {
		switch v := ev.(type) {
		case departure.DepartureCancelled:
			cancelled[v.DepartureID] = v.Reason
		case volume.BookingMoved:
			moved = append(moved, v)
		}
	}
	if len(cancelled) != 2 || cancelled["dep-1"] != usecases.ReasonLaneClosed || cancelled["dep-2"] != usecases.ReasonLaneClosed {
		t.Fatalf("cancelled = %v, want dep-1 and dep-2 with %s", cancelled, usecases.ReasonLaneClosed)
	}
	if len(moved) != 1 || moved[0].AssignmentID != "asg-1" || moved[0].FromDepartureID != "dep-1" || moved[0].ToDepartureID != "dep-other" {
		t.Fatalf("moved = %+v, want asg-1 from dep-1 to dep-other", moved)
	}
	if got := e.departure("dep-other").Booked(); got != 1 {
		t.Fatalf("dep-other booked = %d", got)
	}
	if l, _ := e.store.Lanes().Get(e.ctx, "lane-1"); l.Open {
		t.Fatal("lane-1 must be closed")
	}
}

func TestLaneClosedAgainCancelsNothingMore(t *testing.T) {
	e := newEnv(t)
	e.closedLaneWorld()
	e.must(e.svc.HandleLaneClosed(e.ctx, "evt-close", usecases.LaneInput{LaneID: "lane-1"}))
	before := e.store.Counts()
	mark := len(e.outbox.Events())
	e.must(e.svc.HandleLaneClosed(e.ctx, "evt-close", usecases.LaneInput{LaneID: "lane-1"}))
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if got := len(e.outbox.Events()); got != mark {
		t.Fatalf("a redelivered or repeated LaneClosed raised %d events", got-mark)
	}
	if e.store.Counts().VersionSum != before.VersionSum {
		t.Fatal("a repeated LaneClosed changes no departure")
	}
}

func TestHorizonRollSchedulesNothingOnAClosedLane(t *testing.T) {
	e := newEnv(t)
	e.scheduleWorld()
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if rep := e.generate(); rep.Scheduled != 0 {
		t.Fatalf("report = %+v, want nothing scheduled on a closed lane", rep)
	}
}

func TestLaneClosedCancelsAtMostOnePassAndLogsTheRest(t *testing.T) {
	e := newEnv(t)
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	for i := 0; i < 501; i++ {
		e.departureOnLane(fmt.Sprintf("dep-%03d", i), "lane-1", departure.KindLinehaul, time.Duration(i+1)*time.Minute, 5)
	}
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if got := len(eventsOf[departure.DepartureCancelled](e)); got != 500 {
		t.Fatalf("cancelled = %d, want the cap of 500", got)
	}
	if got := e.departure("dep-500").State(); got != departure.StateScheduled {
		t.Fatalf("the departure past the cap is %s, want SCHEDULED", got)
	}
}

func TestClosedLaneMovesThePickupsToAnotherOpenLaneNow(t *testing.T) {
	e := newEnv(t)
	e.pickupWorld()
	e.node("n-ds", network.DeliveryStation, network.OperatorNetwork, network.StatusActive)
	e.lane("lane-ds", "n-fc", "n-ds", network.ModeGround, true)
	e.generate()
	pickups := e.listAll(repository.DepartureFilter{State: departure.StateScheduled})
	if len(pickups) != 10 || pickups[0].LaneID() != "lane-fc" {
		t.Fatalf("setup: %d pickups, first on %s", len(pickups), pickups[0].LaneID())
	}
	e.lock("asg-1", "n-fc", string(pickups[0].ID()))
	mark := len(e.outbox.Events())
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-fc"}))
	var moved []volume.BookingMoved
	failed := 0
	for _, ev := range e.outbox.Events()[mark:] {
		switch v := ev.(type) {
		case volume.BookingMoved:
			moved = append(moved, v)
		case volume.BookingFailed:
			failed++
		}
	}
	if failed != 0 || len(moved) != 1 || moved[0].FromDepartureID != pickups[0].ID() {
		t.Fatalf("one close raised %d BookingFailed and moves %+v, want exactly one BookingMoved from %s", failed, moved, pickups[0].ID())
	}
	scheduled := e.listAll(repository.DepartureFilter{State: departure.StateScheduled})
	if len(scheduled) != 10 {
		t.Fatalf("scheduled after close = %d, want 10 pickups on the other lane", len(scheduled))
	}
	for _, d := range scheduled {
		if d.LaneID() != "lane-ds" {
			t.Fatalf("%s is on %s, want lane-ds", d.ID(), d.LaneID())
		}
	}
	vol := e.volume("asg-1")
	if vol.State() != volume.StateBooked {
		t.Fatalf("asg-1 is %s, want re-seated on a lane-ds pickup", vol.State())
	}
	if d := e.departure(string(vol.BookedOn())); d.LaneID() != "lane-ds" || !d.CutoffAt().Equal(pickups[0].CutoffAt()) {
		t.Fatalf("asg-1 booked on %s (lane %s, cutoff %s), want the lane-ds pickup at the cutoff %s",
			d.ID(), d.LaneID(), d.CutoffAt(), pickups[0].CutoffAt())
	}
}

func TestACancelledDepartureRebooksOnAPickupWithTheSameCutoff(t *testing.T) {
	e := newEnv(t)
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	e.lane("lane-2", "n-fc", "n-sc", network.ModeGround, true)
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-2", "lane-2", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	e.lock("asg-1", "n-fc", "dep-1")
	_, err := e.svc.CancelDeparture(e.ctx, "dep-1", "weather")
	e.must(err)
	if got := e.volume("asg-1").BookedOn(); got != "dep-2" {
		t.Fatalf("asg-1 moved to %s, want dep-2 (same cutoff as the cancelled dep-1)", got)
	}
}

// pastCutoffDeparture saves a SCHEDULED departure of lane-1 that cuts off at
// t0+1h and leaves at t0+3h.
func (e *env) pastCutoffDeparture(id string) {
	e.t.Helper()
	d, _, err := departure.Schedule(departure.Spec{
		ID: departure.ID(id), LaneID: "lane-1", Kind: departure.KindLinehaul, OriginNodeID: "n-fc", DestinationNodeID: "n-sc",
		OriginType: network.FulfillmentCenter, DestinationType: network.SortationCenter,
		CutoffAt: t0.Add(time.Hour), DepartsAt: t0.Add(3 * time.Hour), ArrivesAt: t0.Add(5 * time.Hour), CapacityPackages: 5,
	}, true, t0)
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, d))
}

func TestClosedLaneCancelsADeparturePastItsCutoffThatHasNotLeft(t *testing.T) {
	e := newEnv(t)
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	e.pastCutoffDeparture("dep-late")
	e.clock.Set(t0.Add(2 * time.Hour))
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if got := e.departure("dep-late").State(); got != departure.StateCancelled {
		t.Fatalf("a departure past its cutoff but not yet left is %s, want CANCELLED", got)
	}
}

func TestHorizonRollCancelsWhatAClosedLaneLeftPastTheCap(t *testing.T) {
	e := newEnv(t)
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	for i := 0; i < 502; i++ {
		e.departureOnLane(fmt.Sprintf("dep-%03d", i), "lane-1", departure.KindLinehaul, time.Duration(i+1)*time.Minute, 5)
	}
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if got := len(e.listAll(repository.DepartureFilter{State: departure.StateScheduled})); got != 2 {
		t.Fatalf("after the close %d left, want the 2 past the cap", got)
	}
	e.generate()
	if got := len(e.listAll(repository.DepartureFilter{State: departure.StateScheduled})); got != 0 {
		t.Fatalf("after one HorizonRoll %d departures of the closed lane are still SCHEDULED", got)
	}
}
