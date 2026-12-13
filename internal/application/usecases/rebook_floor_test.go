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

// Where a booking that cannot stay on its departure goes next (ADR 0002 A14,
// A15; ADR 0018): from the cutoff of the departure it leaves, inclusive for a
// CANCELLED or FULL departure (never that departure itself), strictly later
// for a CLOSED one, and always after now.

// pickupOnLane saves a SCHEDULED pickup of n-fc with its own cutoff and departsAt.
func (e *env) pickupOnLane(id, lane string, cutoff, departs time.Duration, capacity int) {
	e.t.Helper()
	d, _, err := departure.Schedule(departure.Spec{
		ID: departure.ID(id), LaneID: lane, Kind: departure.KindPickup, OriginNodeID: "n-fc", DestinationNodeID: "n-sc",
		OriginType: network.FulfillmentCenter, DestinationType: network.SortationCenter,
		CutoffAt: t0.Add(cutoff), DepartsAt: t0.Add(departs), ArrivesAt: t0.Add(departs + 2*time.Hour), CapacityPackages: capacity,
	}, true, t0)
	e.must(err)
	e.must(e.store.Departures().Save(e.ctx, d))
}

func (e *env) twoLanesFromTheNode() {
	e.t.Helper()
	e.lane("lane-1", "n-fc", "n-sc", network.ModeGround, true)
	e.lane("lane-2", "n-fc", "n-sc", network.ModeGround, true)
}

func (e *env) bookedOn(asg string, want departure.ID) {
	e.t.Helper()
	if got := e.volume(asg).BookedOn(); got != want {
		e.t.Fatalf("%s is booked on %q, want %s", asg, got, want)
	}
}

func TestRetryOfACancelledFailureTakesTheSameCutoff(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-2", "lane-2", departure.KindPickup, 3*time.Hour, 0)
	e.lock("asg-1", "n-fc", "dep-1")
	_, err := e.svc.CancelDeparture(e.ctx, "dep-1", "weather")
	e.must(err)
	if v := e.volume("asg-1"); v.State() != volume.StateFailed || v.FailedReason() != volume.ReasonDepartureCancelled {
		t.Fatalf("setup: asg-1 is %s / %s, want FAILED DEPARTURE_CANCELLED", v.State(), v.FailedReason())
	}
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	e.clock.Set(t0.Add(time.Hour))
	_, err = e.svc.ChangeDepartureCapacity(e.ctx, "dep-2", 5) // RetryFailedBooking
	e.must(err)
	e.bookedOn("asg-1", "dep-2")
}

func TestRetryOfAFullFailureTakesASameCutoffPickupOnAnotherLane(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 0)
	e.lock("asg-1", "n-fc", "dep-1")
	if v := e.volume("asg-1"); v.State() != volume.StateFailed || v.FailedReason() != volume.ReasonDepartureFull {
		t.Fatalf("setup: asg-1 is %s / %s, want FAILED DEPARTURE_FULL", v.State(), v.FailedReason())
	}
	e.departureOnLane("dep-2", "lane-2", departure.KindPickup, 3*time.Hour, 0)
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	_, err := e.svc.ChangeDepartureCapacity(e.ctx, "dep-2", 5)
	e.must(err)
	e.bookedOn("asg-1", "dep-2")
}

func TestRetryOfAFullFailureNeverReseatsOnTheDepartureItFailedOn(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 0)
	e.lock("asg-1", "n-fc", "dep-1")
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	_, err := e.svc.ChangeDepartureCapacity(e.ctx, "dep-1", 5)
	e.must(err)
	e.bookedOn("asg-1", "dep-3") // never dep-1, the departure it failed on
}

func TestLockOnAFullPickupTakesASameCutoffPickupOnAnotherLane(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 0)
	e.departureOnLane("dep-2", "lane-2", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	e.lock("asg-1", "n-fc", "dep-1")
	e.bookedOn("asg-1", "dep-2")
}

func TestLockOnAClosedPickupNeedsAStrictlyLaterCutoff(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.departureOnLane("dep-1", "lane-1", departure.KindPickup, 3*time.Hour, 5)
	closed := e.departure("dep-1")
	e.must(closed.Close())
	e.must(e.store.Departures().Save(e.ctx, closed))
	e.departureOnLane("dep-2", "lane-2", departure.KindPickup, 3*time.Hour, 5)
	e.departureOnLane("dep-3", "lane-2", departure.KindPickup, 27*time.Hour, 5)
	e.lock("asg-1", "n-fc", "dep-1")
	e.bookedOn("asg-1", "dep-3")
}

func TestPastCutoffCancelSkipsTheClosedSameCutoffPickup(t *testing.T) {
	e := newEnv(t)
	e.twoLanesFromTheNode()
	e.pickupOnLane("p-late", "lane-1", time.Hour, 3*time.Hour, 5)
	e.pickupOnLane("p-same", "lane-2", time.Hour, 3*time.Hour, 5)
	e.pickupOnLane("p-next", "lane-2", 25*time.Hour, 27*time.Hour, 5)
	e.lock("asg-1", "n-fc", "p-late")
	e.clock.Set(t0.Add(2 * time.Hour)) // past both cutoffs, before departsAt
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-1"}))
	if got := e.departure("p-late").State(); got != departure.StateCancelled {
		t.Fatalf("p-late is %s, want CANCELLED", got)
	}
	e.bookedOn("asg-1", "p-next")
	if got := e.departure("p-same").Booked(); got != 0 {
		t.Fatalf("p-same took %d bookings after its cutoff", got)
	}
}

// oneSeatVendorFC saves an ACTIVE vendor fulfillment center whose pickups
// hold one package each.
func (e *env) oneSeatVendorFC(id string) {
	e.t.Helper()
	p := standardProfile()
	p.Cutoffs = []network.Cutoff{{LocalTime: "18:00", MaxOrders: 1}}
	e.must(e.store.Nodes().Save(e.ctx, network.NodeView{ID: id, Type: network.FulfillmentCenter, Operator: network.OperatorVendor,
		Timezone: zone, Status: network.StatusActive, Generation: 1, Profile: &p}))
}

func TestClosedLaneSeatsItsDisplacedBookingsBeforeOlderFailures(t *testing.T) {
	e := newEnv(t)
	e.node("n-sc", network.SortationCenter, network.OperatorNetwork, network.StatusActive)
	e.node("n-ds", network.DeliveryStation, network.OperatorNetwork, network.StatusActive)
	e.oneSeatVendorFC("n-fc")
	e.lane("lane-fc", "n-fc", "n-sc", network.ModeGround, true)
	e.lane("lane-ds", "n-fc", "n-ds", network.ModeGround, true)
	e.generate()
	pickups := e.listAll(repository.DepartureFilter{State: departure.StateScheduled})
	if len(pickups) != 10 || pickups[0].Capacity() != 1 {
		t.Fatalf("setup: %d pickups, capacity %d", len(pickups), pickups[0].Capacity())
	}
	for i, p := range pickups {
		e.lock(fmt.Sprintf("asg-%d", i), "n-fc", string(p.ID()))
	}
	e.lock("asg-old", "n-fc", string(pickups[0].ID())) // every pickup is full
	if v := e.volume("asg-old"); v.State() != volume.StateFailed {
		t.Fatalf("setup: asg-old is %s, want FAILED", v.State())
	}
	e.must(e.svc.HandleLaneClosed(e.ctx, nextID(), usecases.LaneInput{LaneID: "lane-fc"}))
	for i, p := range pickups {
		v := e.volume(fmt.Sprintf("asg-%d", i))
		if v.State() != volume.StateBooked {
			t.Fatalf("displaced asg-%d is %s, want BOOKED", i, v.State())
		}
		if on := e.departure(string(v.BookedOn())); on.LaneID() != "lane-ds" || !on.CutoffAt().Equal(p.CutoffAt()) {
			t.Fatalf("displaced asg-%d sits on %s (lane %s, cutoff %s), want lane-ds at %s", i, on.ID(), on.LaneID(), on.CutoffAt(), p.CutoffAt())
		}
	}
	if v := e.volume("asg-old"); v.State() != volume.StateFailed {
		t.Fatalf("the older failure took a seat (%s) before the displaced bookings", v.BookedOn())
	}
}
