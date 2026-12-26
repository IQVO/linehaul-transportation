package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/adapters/kafka/cloudevents"
	"github.com/claudioed/linehaul-transportation/internal/adapters/kafka/wire"
	"github.com/claudioed/linehaul-transportation/internal/adapters/outbound/memory"
	"github.com/claudioed/linehaul-transportation/internal/application/ports"
	"github.com/claudioed/linehaul-transportation/internal/application/usecases"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/volume"
)

// lsDep is the model of one stored departure; lsVol of one expected-volume row; lsEvent of one
// published CloudEvent (type and subject).
type lsDep struct {
	origin           string
	kind             departure.Kind
	cutoff           time.Time
	state            departure.State
	capacity, booked int
}

type lsVol struct {
	state    volume.State
	bookedOn departure.ID
	failedOn departure.ID
	reason   volume.Reason
	failedAt time.Time
}

type lsEvent struct{ typ, subject string }

// lsDelivery is one consumed event the service accepted: redelivering it (same CloudEvents id)
// must change nothing and publish nothing.
type lsDelivery struct {
	id  string
	run func(id string) error
}

// lsFixture: pickups from n-fc around the clock (one already past its cutoff, a pair sharing a
// cutoff, one with no capacity, one CLOSED with a SCHEDULED twin on the same cutoff), a pickup from
// another origin and a linehaul.
var lsFixture = []struct {
	id       departure.ID
	origin   string
	kind     departure.Kind
	cutoffIn time.Duration
	capacity int
	closed   bool
}{
	{"P0", "n-fc", departure.KindPickup, -time.Hour, 3, false},
	{"P1", "n-fc", departure.KindPickup, time.Hour, 1, false},
	{"P2", "n-fc", departure.KindPickup, 2 * time.Hour, 1, false},
	{"P3", "n-fc", departure.KindPickup, 2 * time.Hour, 2, false},
	{"P4", "n-fc", departure.KindPickup, 6 * time.Hour, 0, false},
	{"C1", "n-fc", departure.KindPickup, 4 * time.Hour, 2, true},
	{"P5", "n-fc", departure.KindPickup, 4 * time.Hour, 1, false},
	{"X1", "n-x", departure.KindPickup, 3 * time.Hour, 1, false},
	{"L1", "n-fc", departure.KindLinehaul, 5 * time.Hour, 1, false},
}

var (
	lsDepIDs      = []departure.ID{"P0", "P1", "P2", "P3", "P4", "P5", "C1", "X1", "L1", "NOPE"}
	lsAssignments = []string{"as-1", "as-2", "as-3", "as-4"}
)

func lsType(name string) string {
	return "com.retailnetwork.logistics.linehaul-transportation.departure." + name
}

// lsHarness drives the use case service over the in-memory adapters (a rolling-back unit of work,
// the inbox, the outbox) against a model of the departures, the expected volumes, the processed
// CloudEvents ids and the published CloudEvents.
type lsHarness struct {
	ctx   context.Context
	store *memory.Store
	clock *memory.Clock
	svc   *usecases.Service
	cov   *modelCoverage

	deps      map[departure.ID]*lsDep
	vols      map[string]*lsVol
	published []lsEvent
	delivered []lsDelivery
	events    int
}

func newLsHarness(t *rapid.T, cov *modelCoverage) *lsHarness {
	store := memory.NewStore()
	h := &lsHarness{ctx: context.Background(), store: store, clock: memory.NewClock(t0), cov: cov, deps: map[departure.ID]*lsDep{}, vols: map[string]*lsVol{}}
	h.svc = usecases.New(usecases.Deps{
		UoW: store.UnitOfWork(), Departures: store.Departures(), Schedules: store.Schedules(), Loads: store.Loads(),
		Nodes: store.Nodes(), Lanes: store.Lanes(), Volumes: store.Volumes(), Destinations: store.Destinations(), Inbox: store.Inbox(), Outbox: store.Outbox(),
		Clock: h.clock, IDs: &memory.SequentialIDs{},
	})
	for _, f := range lsFixture {
		d, _, err := departure.Schedule(departure.Spec{
			ID: f.id, LaneID: "lane-1", Kind: f.kind, OriginNodeID: f.origin, DestinationNodeID: "n-sc",
			OriginType: network.FulfillmentCenter, DestinationType: network.SortationCenter,
			CutoffAt: t0.Add(f.cutoffIn), DepartsAt: t0.Add(f.cutoffIn), ArrivesAt: t0.Add(f.cutoffIn + 2*time.Hour), CapacityPackages: f.capacity,
		}, true, t0)
		state := departure.StateScheduled
		if err == nil {
			err = store.Departures().Save(h.ctx, d)
		}
		if err == nil && f.closed {
			if err, state = d.Close(), departure.StateClosed; err == nil {
				err = store.Departures().Save(h.ctx, d)
			}
		}
		if err != nil {
			t.Fatalf("fixture %s: %v", f.id, err)
		}
		h.deps[f.id] = &lsDep{origin: f.origin, kind: f.kind, cutoff: t0.Add(f.cutoffIn), state: state, capacity: f.capacity}
	}
	return h
}

func (h *lsHarness) now() time.Time { return h.clock.Now() }

// step moves the clock one second, so every failure has its own instant (the retry order is
// oldest failure first).
func (h *lsHarness) step() { h.clock.Advance(time.Second) }

func (h *lsHarness) eventID() string {
	h.events++
	return fmt.Sprintf("ev-%d", h.events)
}

func (h *lsHarness) publish(name string, subject departure.ID) {
	h.published = append(h.published, lsEvent{lsType(name), string(subject)})
}

// next is the model's choice of the departure that takes a booking: same origin, PICKUP,
// SCHEDULED, cutoff after now, room, cutoff after the floor (at or after it when inclusive), never
// skip; the earliest cutoff wins, then the lowest id. A linear scan, not the repository filter.
func (h *lsHarness) next(origin string, floor time.Time, inclusive bool, skip departure.ID) departure.ID {
	var best departure.ID
	for id, d := range h.deps {
		if id == skip || d.origin != origin || d.kind != departure.KindPickup || d.state != departure.StateScheduled ||
			!d.cutoff.After(h.now()) || d.booked >= d.capacity || !lsAboveFloor(d.cutoff, floor, inclusive, h.now()) {
			continue
		}
		if b := h.deps[best]; best == "" || d.cutoff.Before(b.cutoff) || (d.cutoff.Equal(b.cutoff) && id < best) {
			best = id
		}
	}
	return best
}

func lsAboveFloor(cutoff, floor time.Time, inclusive bool, now time.Time) bool {
	switch {
	case !floor.After(now):
		return true
	case inclusive:
		return !cutoff.Before(floor)
	}
	return cutoff.After(floor)
}

// book books one package when the departure takes it (SCHEDULED, not after its cutoff, room)
// and publishes DepartureCapacityChanged; otherwise it names the BookingFailed reason.
func (h *lsHarness) book(id departure.ID) (volume.Reason, bool) {
	d := h.deps[id]
	switch {
	case d.state == departure.StateCancelled:
		return volume.ReasonDepartureCancelled, false
	case d.state != departure.StateScheduled || h.now().After(d.cutoff):
		return volume.ReasonDepartureClosed, false
	case d.booked >= d.capacity:
		return volume.ReasonDepartureFull, false
	}
	d.booked++
	h.publish("DepartureCapacityChanged", id)
	return "", true
}

// rebookOrFail moves the row to the next departure (BookingMoved, subject the new departure) or
// records the failure (BookingFailed, subject the departure it could not stay on).
func (h *lsHarness) rebookOrFail(v *lsVol, from departure.ID, origin string, reason volume.Reason, floor time.Time) string {
	inclusive := reason == volume.ReasonDepartureCancelled || reason == volume.ReasonDepartureFull
	to := h.next(origin, floor, inclusive, from)
	if to == "" {
		*v = lsVol{state: volume.StateFailed, failedOn: from, reason: reason, failedAt: h.now()}
		h.publish("BookingFailed", from)
		return "failed:" + string(reason)
	}
	h.book(to)
	*v = lsVol{state: volume.StateBooked, bookedOn: to}
	h.publish("BookingMoved", to)
	return "moved:" + string(reason)
}

// place is policy BookOnLock: book on the named departure, else rebook or fail.
func (h *lsHarness) place(v *lsVol, target departure.ID) string {
	d, known := h.deps[target]
	if !known {
		return h.rebookOrFail(v, target, "n-fc", volume.ReasonDepartureUnknown, time.Time{})
	}
	reason, ok := h.book(target)
	if ok {
		*v = lsVol{state: volume.StateBooked, bookedOn: target}
		return "booked"
	}
	return h.rebookOrFail(v, target, d.origin, reason, d.cutoff)
}

func (h *lsHarness) lock(t *rapid.T) {
	h.step()
	a := rapid.SampledFrom(lsAssignments).Draw(t, "assignment")
	target := rapid.SampledFrom(append([]departure.ID{"NOPE"}, lsDepIDs...)).Draw(t, "target") // an unknown id twice as often
	follower := ""
	if rapid.IntRange(0, 7).Draw(t, "follower") == 0 {
		follower = "as-carrier"
	}
	run := func(id string) error {
		return h.svc.HandleLocked(h.ctx, id, usecases.LockedInput{AssignmentID: a, ConsolidatedInto: follower,
			Facts: volume.Facts{OrderID: "ord-1", GroupNo: 1, NodeID: "n-fc", DepartureID: target}})
	}
	h.consumed(t, run)
	v := h.vols[a]
	switch {
	case follower != "":
		h.cov.ran("lock:follower")
	case v != nil && (v.state == volume.StateCancelled || v.state == volume.StateBooked):
		h.cov.ran("lock:skip")
	default:
		if v == nil {
			v = &lsVol{}
			h.vols[a] = v
		}
		h.cov.ran("lock:" + h.place(v, target))
	}
}

// consumed runs a consumed event under a fresh CloudEvents id; the service must accept it.
func (h *lsHarness) consumed(t *rapid.T, run func(id string) error) {
	id := h.eventID()
	if err := run(id); err != nil {
		t.Fatalf("consumed event %s: %v", id, err)
	}
	h.delivered = append(h.delivered, lsDelivery{id: id, run: run})
}

func (h *lsHarness) unassign(t *rapid.T) {
	if rapid.IntRange(0, 2).Draw(t, "unassignGate") > 0 {
		return // a cancelled row takes no more bookings: run it one time in three
	}
	h.step()
	a := rapid.SampledFrom(lsAssignments).Draw(t, "assignment")
	h.consumed(t, func(id string) error {
		return h.svc.HandleCancelled(h.ctx, id, usecases.AssignmentInput{AssignmentID: a})
	})
	v := h.vols[a]
	if v == nil {
		v = &lsVol{}
		h.vols[a] = v
	}
	if v.state == volume.StateCancelled {
		h.cov.ran("unassign:again")
		return
	}
	*v = lsVol{state: volume.StateCancelled, bookedOn: v.bookedOn} // the booking stays in place (A16)
	h.cov.ran("unassign")
}

// redeliver sends an accepted event again with the same CloudEvents id: the inbox claim makes it
// a no-op (the invariant check proves nothing changed and nothing was published).
func (h *lsHarness) redeliver(t *rapid.T) {
	if len(h.delivered) == 0 {
		return
	}
	d := rapid.SampledFrom(h.delivered).Draw(t, "redelivery")
	if err := d.run(d.id); err != nil {
		t.Fatalf("redelivery of %s: %v", d.id, err)
	}
	h.cov.ran("redeliver")
}

func (h *lsHarness) tick(t *rapid.T) {
	h.clock.Advance(time.Duration(rapid.IntRange(0, 25).Draw(t, "tickMin")) * time.Minute)
}

// refused checks a predicted refusal: the documented error, and (by the invariant check) nothing
// stored and nothing published.
func (h *lsHarness) refused(t *rapid.T, label string, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", label, err, want)
	}
	h.cov.ran("err:" + label)
}

func (h *lsHarness) predictCancel(id departure.ID, reasonOK bool) (string, error) {
	d, known := h.deps[id]
	switch {
	case !known:
		return "cancel:unknown", ports.ErrNotFound
	case d.state == departure.StateCancelled:
		return "cancel:already", nil
	case d.state != departure.StateScheduled:
		return "cancel:state", shared.ErrIllegalTransition
	case !reasonOK:
		return "cancel:reason", shared.ErrValidation
	}
	return "cancel", nil
}

func (h *lsHarness) cancelDeparture(t *rapid.T) {
	h.step()
	id := rapid.SampledFrom(lsDepIDs).Draw(t, "departure")
	reasonOK := rapid.IntRange(0, 5).Draw(t, "reasonOK") > 0
	reason := map[bool]string{true: "weather", false: " "}[reasonOK]
	label, want := h.predictCancel(id, reasonOK)
	view, err := h.svc.CancelDeparture(h.ctx, string(id), reason)
	if want != nil {
		h.refused(t, label, err, want)
		return
	}
	if err != nil || view.DepartureID != string(id) || view.State != string(departure.StateCancelled) {
		t.Fatalf("%s %s: view %+v err %v", label, id, view, err)
	}
	if label == "cancel" {
		h.cancelModel(id)
	}
	h.cov.ran("ok:" + label)
}

// cancelModel cancels the departure, then moves every BOOKED row off it in assignment order.
func (h *lsHarness) cancelModel(id departure.ID) {
	d := h.deps[id]
	d.state = departure.StateCancelled
	h.publish("DepartureCancelled", id)
	for _, a := range lsSorted(h.vols) {
		v := h.vols[a]
		if v.state != volume.StateBooked || v.bookedOn != id {
			continue
		}
		if d.booked > 0 {
			d.booked-- // released on the cancelled departure: no event (A15)
		}
		h.cov.ran("cancel:rebook:" + h.rebookOrFail(v, id, d.origin, volume.ReasonDepartureCancelled, d.cutoff))
	}
}

func lsSorted(m map[string]*lsVol) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (h *lsHarness) predictCapacity(id departure.ID, c int) (string, error) {
	d, known := h.deps[id]
	switch {
	case !known:
		return "capacity:unknown", ports.ErrNotFound
	case d.state != departure.StateScheduled:
		return "capacity:state", shared.ErrIllegalTransition
	case c < 0:
		return "capacity:range", shared.ErrValidation
	case c < d.booked:
		return "capacity:below", departure.ErrDepartureFull
	case c == d.capacity:
		return "capacity:same", nil
	}
	return "capacity", nil
}

func (h *lsHarness) changeCapacity(t *rapid.T) {
	h.step()
	id := rapid.SampledFrom(lsDepIDs).Draw(t, "departure")
	b, c := 0, 0
	if d := h.deps[id]; d != nil {
		b, c = d.booked, d.capacity
	}
	h.capacityTo(t, id, rapid.SampledFrom([]int{-1, b - 1, b, c, c + 1, c + 1, c + 2}).Draw(t, "capacity"))
}

// raise gives one more seat to a SCHEDULED pickup of n-fc through the same checked command: that
// is what triggers RetryFailedBooking, which a uniform draw reaches too rarely at 100 checks.
func (h *lsHarness) raise(t *rapid.T) {
	var open []departure.ID
	for _, id := range lsDepIDs {
		if d := h.deps[id]; d != nil && d.kind == departure.KindPickup && d.origin == "n-fc" && d.state == departure.StateScheduled {
			open = append(open, id)
		}
	}
	if len(open) == 0 {
		return
	}
	h.step()
	id := rapid.SampledFrom(open).Draw(t, "raise")
	h.capacityTo(t, id, h.deps[id].capacity+1)
}

func (h *lsHarness) capacityTo(t *rapid.T, id departure.ID, n int) {
	label, want := h.predictCapacity(id, n)
	view, err := h.svc.ChangeDepartureCapacity(h.ctx, string(id), n)
	if want != nil {
		h.refused(t, label, err, want)
		return
	}
	if err != nil || view.CapacityPackages != n {
		t.Fatalf("%s %s to %d: view %+v err %v", label, id, n, view, err)
	}
	d := h.deps[id]
	before := d.capacity - d.booked
	if label == "capacity" {
		d.capacity = n
		h.publish("DepartureCapacityChanged", id)
	}
	if d.kind == departure.KindPickup && d.capacity-d.booked > before {
		h.cov.ran(fmt.Sprintf("capacity:retry:%d", min(h.retryFailed(d.origin), 1)))
	}
	h.cov.ran("ok:" + label)
}

// retryFailed is policy RetryFailedBooking in the model: the FAILED rows of the node, oldest
// failure first (then assignment id), each moved to the next pickup after the departure it failed
// on; it stops at the first row that finds no seat. It returns how many rows it seated.
func (h *lsHarness) retryFailed(node string) int {
	var failed []string
	for _, a := range lsSorted(h.vols) {
		if h.vols[a].state == volume.StateFailed {
			failed = append(failed, a) // every row of this fixture belongs to n-fc
		}
	}
	if node != "n-fc" {
		return 0
	}
	sort.SliceStable(failed, func(i, j int) bool { return h.vols[failed[i]].failedAt.Before(h.vols[failed[j]].failedAt) })
	seated := 0
	for i, a := range failed {
		v := h.vols[a]
		var floor time.Time
		if fd, ok := h.deps[v.failedOn]; ok {
			floor = fd.cutoff
		}
		to := h.next(node, floor, v.reason == volume.ReasonDepartureCancelled || v.reason == volume.ReasonDepartureFull, v.failedOn)
		if to == "" {
			if i < len(failed)-1 {
				h.cov.ran("retry:stop-before-later-rows")
			}
			break
		}
		h.book(to)
		*v = lsVol{state: volume.StateBooked, bookedOn: to}
		h.publish("BookingMoved", to)
		seated++
	}
	return seated
}

// check is the invariant action: every departure and row in the store equals the model, no other
// row exists, each accepted CloudEvents id is claimed once, the outbox decodes (through the real
// wire encoder and cloudevents.Decode) to exactly the model's CloudEvents, and a departure's booked
// count equals the rows whose booking sits on it (no seat is lost or doubled).
func (h *lsHarness) check(t *rapid.T) {
	seats := map[departure.ID]int{}
	for _, a := range lsSorted(h.vols) {
		want := h.vols[a]
		v, err := h.store.Volumes().Get(h.ctx, a)
		if err != nil {
			t.Fatalf("row %s: %v", a, err)
		}
		got := lsVol{state: v.State(), bookedOn: v.BookedOn(), failedOn: v.FailedOn(), reason: v.FailedReason(), failedAt: v.FailedAt()}
		if !reflect.DeepEqual(got, *want) {
			t.Fatalf("row %s = %+v, model %+v", a, got, *want)
		}
		if want.bookedOn != "" {
			seats[want.bookedOn]++
		}
	}
	for id, want := range h.deps {
		d, err := h.store.Departures().Get(h.ctx, id)
		if err != nil || d.State() != want.state || d.Capacity() != want.capacity || d.Booked() != want.booked {
			t.Fatalf("departure %s = %v %d/%d (%v), model %s %d/%d", id, d.State(), d.Booked(), d.Capacity(), err, want.state, want.booked, want.capacity)
		}
		if want.booked != seats[id] {
			t.Fatalf("departure %s holds %d bookings but %d rows sit on it", id, want.booked, seats[id])
		}
	}
	if c := h.store.Counts(); c.Volumes != len(h.vols) || c.Processed != len(h.delivered) || c.OutboxEvents != len(h.published) {
		t.Fatalf("store counts %+v, model rows %d processed %d events %d", c, len(h.vols), len(h.delivered), len(h.published))
	}
	h.checkWire(t)
}

func (h *lsHarness) checkWire(t *rapid.T) {
	n := 0
	enc := wire.Encoder{NewID: func() string { n++; return fmt.Sprintf("ce-%d", n) }}
	var got []lsEvent
	for _, ev := range h.store.Outbox().Events() {
		msg, err := enc.Encode(ev)
		if err != nil {
			t.Fatalf("encode %T: %v", ev, err)
		}
		ce, err := cloudevents.Decode(msg.Value)
		if err != nil || ce.SpecVersion() != "1.0" {
			t.Fatalf("decode %s: %v (specversion %q)", msg.EventType, err, ce.SpecVersion())
		}
		got = append(got, lsEvent{ce.Type(), ce.Subject()})
	}
	if !reflect.DeepEqual(got, h.published) {
		t.Fatalf("published %v, model %v", got, h.published)
	}
}

func (h *lsHarness) states() []string {
	var out []string
	for _, v := range h.vols {
		out = append(out, "row:"+string(v.state))
	}
	for _, d := range h.deps {
		if d.state == departure.StateCancelled && d.booked > 0 {
			out = append(out, "cancelled-holding")
		}
	}
	return out
}

func runServiceModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		h := newLsHarness(t, cov)
		cov.repeat(t, map[string]func(*rapid.T){
			"lock": h.lock, "lock2": h.lock, "lock3": h.lock, "unassign": h.unassign, "redeliver": h.redeliver, "tick": h.tick,
			"cancel": h.cancelDeparture, "capacity": h.changeCapacity, "raise": h.raise,
		}, h.check, h.states)
	})
}

// TestServiceBookingModelProp drives the use case service over the in-memory adapters through
// random FulfillmentLocked (policy BookOnLock, follower locks), FulfillmentCancelled, redelivered
// CloudEvents, CancelDeparture (rebooking, A15) and ChangeDepartureCapacity (policy
// RetryFailedBooking, ADR 0017) commands and a moving clock, including refused commands (unknown,
// illegal state, invalid reason or capacity), against an independent model of the departures, the
// expected volumes and the published CloudEvents: after every step the stored state, the inbox
// claims, the CloudEvents type, subject and count on the wire, and seat conservation are checked.
// A redelivered CloudEvents id changes nothing and publishes nothing.
func TestServiceBookingModelProp(t *testing.T) {
	runServiceModel(t, nil)
}

// TestServiceBookingModelPropCoverage runs the same harness, pooling five runs at rapid's default
// 100 checks (about 30 outcomes; the rarest, a lock on an unknown departure with no pickup left,
// needs every n-fc pickup full or past its cutoff), and fails unless every action and outcome
// (booked, moved and failed for every reason, rebooking on cancel, a retry that seats a row and one
// that stops before later rows) was reached.
func TestServiceBookingModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 5 {
		runServiceModel(t, cov)
	}
	cov.require(t, []string{
		"lock:follower", "lock:skip", "lock:booked", "lock:moved:DEPARTURE_FULL", "lock:moved:DEPARTURE_CLOSED", "lock:moved:DEPARTURE_UNKNOWN",
		"lock:moved:DEPARTURE_CANCELLED", "lock:failed:DEPARTURE_FULL", "lock:failed:DEPARTURE_UNKNOWN", "lock:failed:DEPARTURE_CANCELLED",
		"unassign", "unassign:again", "redeliver",
		"ok:cancel", "ok:cancel:already", "err:cancel:unknown", "err:cancel:state", "err:cancel:reason", "cancel:rebook:moved:DEPARTURE_CANCELLED",
		"cancel:rebook:failed:DEPARTURE_CANCELLED",
		"ok:capacity", "ok:capacity:same", "err:capacity:unknown", "err:capacity:state", "err:capacity:range", "err:capacity:below",
		"capacity:retry:0", "capacity:retry:1", "retry:stop-before-later-rows",
	}, []string{"row:BOOKED", "row:FAILED", "row:CANCELLED", "cancelled-holding"})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}
