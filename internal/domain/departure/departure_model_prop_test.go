package departure

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// dmModel is the oracle of one Departure: the counters, the state, the version and the instants the
// documented state machine says it holds. It is maps-and-counters simple and never calls the
// aggregate's own helpers.
type dmModel struct {
	capacity, booked int
	state            State
	version          int64
	reason           string
	cancelledAt      time.Time
	departedAt       time.Time
	arrivedAt        time.Time
}

// dmView is what the getters show; it is compared as one value with the model's prediction.
type dmView struct {
	ID                        ID
	LaneID, Origin, Dest      string
	Kind                      Kind
	OriginType, DestType      network.NodeType
	CutoffAt                  time.Time
	State                     State
	Capacity, Booked, Remains int
	Version                   int64
}

// dmHarness drives one Departure against dmModel; one method per command plus the invariant check.
type dmHarness struct {
	d   *Departure
	m   dmModel
	cov *modelCoverage
}

// dmZone re-zones instants so the model sees the commands store and publish them in UTC.
var dmZone = time.FixedZone("BRT", -3*60*60)

// drawAt draws the command instant: around the cutoff (so the cutoff boundary is hit exactly, one
// nanosecond either side and one minute either side), in UTC or in a -03:00 zone.
func dmDrawAt(t *rapid.T) time.Time {
	off := rapid.SampledFrom([]time.Duration{-3 * time.Hour, -time.Minute, -time.Nanosecond, 0, time.Nanosecond, time.Minute, 2 * time.Hour}).Draw(t, "atOffset")
	at := cutoff.Add(off)
	if rapid.Bool().Draw(t, "atZoned") {
		at = at.In(dmZone)
	}
	return at
}

func (h *dmHarness) header(at time.Time) shared.Header {
	return shared.Header{Version: h.m.version, At: at.UTC()}
}

func (h *dmHarness) capEvent(at time.Time) []shared.Event {
	return []shared.Event{DepartureCapacityChanged{
		Header: h.header(at), DepartureID: "dep-1", CapacityPackages: h.m.capacity, BookedPackages: h.m.booked,
		RemainingPackages: h.m.capacity - h.m.booked,
	}}
}

// expect checks one command's answer: a predicted refusal must be that error (errors.Is) with no
// events, and the invariant check after the step proves it changed nothing; an accepted command
// must return exactly the events the model built after applying it.
func (h *dmHarness) expect(t *rapid.T, label string, want, got error, evs []shared.Event, wantEvs func() []shared.Event, apply func()) {
	if want != nil {
		if !errors.Is(got, want) || evs != nil {
			t.Fatalf("%s: err = %v, events %v; want %v and no events (model %+v)", label, got, evs, want, h.m)
		}
		h.cov.ran("err:" + label)
		return
	}
	if got != nil {
		t.Fatalf("%s: unexpected error %v (model %+v)", label, got, h.m)
	}
	apply()
	var want2 []shared.Event
	if wantEvs != nil {
		want2 = wantEvs()
	}
	if !reflect.DeepEqual(evs, want2) {
		t.Fatalf("%s: events %#v, want %#v", label, evs, want2)
	}
	h.cov.ran("ok:" + label)
}

func (h *dmHarness) predictBook(at time.Time) (string, error) {
	switch {
	case h.m.state != StateScheduled:
		return "book:state", ErrDepartureClosed
	case at.After(cutoff):
		return "book:cutoff", ErrDepartureClosed
	case h.m.booked == h.m.capacity:
		return "book:full", ErrDepartureFull
	}
	return "book", nil
}

func (h *dmHarness) book(t *rapid.T) {
	at := dmDrawAt(t)
	label, want := h.predictBook(at)
	evs, err := h.d.Book(at)
	h.expect(t, label, want, err, evs, func() []shared.Event { return h.capEvent(at) }, func() { h.m.booked++; h.m.version++ })
}

func (h *dmHarness) predictRelease() (string, error) {
	switch {
	case h.m.state != StateScheduled && h.m.state != StateCancelled:
		return "release:state", shared.ErrIllegalTransition
	case h.m.booked == 0:
		return "release:empty", shared.ErrIllegalTransition
	case h.m.state == StateCancelled:
		return "release:cancelled", nil
	}
	return "release", nil
}

func (h *dmHarness) release(t *rapid.T) {
	at := dmDrawAt(t)
	label, want := h.predictRelease()
	evs, err := h.d.Release(at)
	var wantEvs func() []shared.Event
	if h.m.state == StateScheduled {
		wantEvs = func() []shared.Event { return h.capEvent(at) }
	}
	h.expect(t, label, want, err, evs, wantEvs, func() { h.m.booked--; h.m.version++ })
}

func (h *dmHarness) predictCapacity(c int) (string, error) {
	switch {
	case h.m.state != StateScheduled:
		return "capacity:state", shared.ErrIllegalTransition
	case c < 0 || c > shared.MaxInt32:
		return "capacity:range", shared.ErrValidation
	case c < h.m.booked:
		return "capacity:below", ErrDepartureFull
	case c == h.m.capacity:
		return "capacity:same", nil
	}
	return "capacity", nil
}

func (h *dmHarness) changeCapacity(t *rapid.T) {
	b, c := h.m.booked, h.m.capacity
	n := rapid.SampledFrom([]int{-1, 0, 1, b - 1, b - 1, b, b + 1, c, c + 1, c + 3, shared.MaxInt32, shared.MaxInt32 + 1}).Draw(t, "capacity")
	at := dmDrawAt(t)
	label, want := h.predictCapacity(n)
	evs, err := h.d.ChangeCapacity(n, at)
	if label == "capacity:same" {
		h.expect(t, label, nil, err, evs, nil, func() {})
		return
	}
	h.expect(t, label, want, err, evs, func() []shared.Event { return h.capEvent(at) }, func() { h.m.capacity = n; h.m.version++ })
}

func (h *dmHarness) closeIt(t *rapid.T) {
	var want error
	label := "close"
	if h.m.state != StateScheduled {
		label, want = "close:state", shared.ErrIllegalTransition
	}
	h.expect(t, label, want, h.d.Close(), nil, nil, func() { h.m.state = StateClosed; h.m.version++ })
}

func (h *dmHarness) depart(t *rapid.T) {
	at := dmDrawAt(t)
	var want error
	label := "depart"
	if h.m.state != StateClosed {
		label, want = "depart:state", shared.ErrIllegalTransition
	}
	evs, err := h.d.RecordDeparture(at)
	h.expect(t, label, want, err, evs,
		func() []shared.Event {
			return []shared.Event{DepartureDeparted{Header: h.header(at), DepartureID: "dep-1", DepartedAt: at.UTC()}}
		},
		func() { h.m.state, h.m.departedAt = StateDeparted, at.UTC(); h.m.version++ })
}

func (h *dmHarness) arrive(t *rapid.T) {
	at := dmDrawAt(t)
	var want error
	label := "arrive"
	if h.m.state != StateDeparted {
		label, want = "arrive:state", shared.ErrIllegalTransition
	}
	evs, err := h.d.RecordArrival(at)
	h.expect(t, label, want, err, evs,
		func() []shared.Event {
			return []shared.Event{DepartureArrived{Header: h.header(at), DepartureID: "dep-1", ArrivedAt: at.UTC()}}
		},
		func() { h.m.state, h.m.arrivedAt = StateArrived, at.UTC(); h.m.version++ })
}

func (h *dmHarness) cancel(t *rapid.T) {
	rc := rapid.SampledFrom(propReasons()).Draw(t, "reason")
	at := dmDrawAt(t)
	var want error
	label := "cancel"
	switch {
	case h.m.state != StateScheduled:
		label, want = "cancel:state", shared.ErrIllegalTransition
	case !rc.valid:
		label, want = "cancel:reason", shared.ErrValidation
	}
	evs, err := h.d.Cancel(rc.text, at)
	h.expect(t, label, want, err, evs,
		func() []shared.Event {
			return []shared.Event{DepartureCancelled{Header: h.header(at), DepartureID: "dep-1", Reason: rc.text, CancelledAt: at.UTC()}}
		},
		func() {
			h.m.state, h.m.reason, h.m.cancelledAt = StateCancelled, rc.text, at.UTC()
			h.m.version++
		})
}

// wantSnapshot is the persisted form the model predicts; the identity fields are the literals of
// baseSpec, never read back from the aggregate.
func (h *dmHarness) wantSnapshot() Snapshot {
	return Snapshot{
		ID: "dep-1", LaneID: "lane-1", Kind: KindPickup, OriginNodeID: "n-fc", DestinationNodeID: "n-sc",
		OriginType: network.FulfillmentCenter, DestinationType: network.SortationCenter,
		CutoffAt: cutoff, DepartsAt: departs, ArrivesAt: arrives,
		CapacityPackages: h.m.capacity, BookedPackages: h.m.booked, State: h.m.state, CancelReason: h.m.reason,
		CancelledAt: h.m.cancelledAt, DepartedAt: h.m.departedAt, ArrivedAt: h.m.arrivedAt, Version: h.m.version,
	}
}

func dmViewOf(d *Departure) dmView {
	return dmView{
		ID: d.ID(), LaneID: d.LaneID(), Origin: d.OriginNodeID(), Dest: d.DestinationNodeID(), Kind: d.Kind(),
		OriginType: d.OriginType(), DestType: d.DestinationType(), CutoffAt: d.CutoffAt(), State: d.State(),
		Capacity: d.Capacity(), Booked: d.Booked(), Remains: d.Remaining(), Version: d.Version(),
	}
}

// dmRezone moves every non-zero instant of a snapshot into another zone: Restore must bring them
// back to UTC.
func dmRezone(s Snapshot) Snapshot {
	for _, p := range []*time.Time{&s.CutoffAt, &s.DepartsAt, &s.ArrivesAt, &s.CancelledAt, &s.DepartedAt, &s.ArrivedAt} {
		if !p.IsZero() {
			*p = p.In(dmZone)
		}
	}
	return s
}

// check is the invariant action: the getters and the persisted form equal the model, booked stays
// within 0..capacity, and Restore of the (re-zoned) snapshot gives the same departure back.
func (h *dmHarness) check(t *rapid.T) {
	want := h.wantSnapshot()
	wantView := dmView{
		ID: "dep-1", LaneID: "lane-1", Origin: "n-fc", Dest: "n-sc", Kind: KindPickup,
		OriginType: network.FulfillmentCenter, DestType: network.SortationCenter, CutoffAt: cutoff, State: h.m.state,
		Capacity: h.m.capacity, Booked: h.m.booked, Remains: h.m.capacity - h.m.booked, Version: h.m.version,
	}
	if got := dmViewOf(h.d); got != wantView {
		t.Fatalf("getters %+v, model %+v", got, wantView)
	}
	if got := h.d.Snapshot(); got != want {
		t.Fatalf("snapshot %+v, model %+v", got, want)
	}
	if h.m.booked < 0 || h.m.booked > h.m.capacity {
		t.Fatalf("model booked %d outside 0..%d", h.m.booked, h.m.capacity)
	}
	back, err := Restore(dmRezone(want))
	if err != nil {
		t.Fatalf("a reachable departure does not restore: %v (%+v)", err, want)
	}
	if got := back.Snapshot(); got != want {
		t.Fatalf("Restore(Snapshot) = %+v, want %+v", got, want)
	}
}

func (h *dmHarness) states() []string {
	out := []string{string(h.m.state)}
	if h.m.capacity > 0 && h.m.booked == h.m.capacity {
		out = append(out, "full")
	}
	if h.m.state == StateCancelled && h.m.booked > 0 {
		out = append(out, "cancelled-with-bookings")
	}
	return out
}

// runDepartureModel schedules one departure (capacity drawn at 0, 1 and a few more, spec instants
// in UTC or re-zoned) and runs the command harness on it.
func runDepartureModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		capacity := rapid.SampledFrom([]int{0, 1, 1, 2, 3, 5}).Draw(t, "initialCapacity")
		s := baseSpec()
		s.CapacityPackages = capacity
		if rapid.Bool().Draw(t, "specZoned") {
			s.CutoffAt, s.DepartsAt, s.ArrivesAt = s.CutoffAt.In(dmZone), s.DepartsAt.In(dmZone), s.ArrivesAt.In(dmZone)
		}
		at := dmDrawAt(t)
		d, evs, err := Schedule(s, true, at)
		if err != nil {
			t.Fatalf("Schedule: %v", err)
		}
		wantEv := DepartureScheduled{
			Header: shared.Header{Version: 1, At: at.UTC()}, DepartureID: "dep-1", LaneID: "lane-1", Kind: KindPickup,
			OriginNodeID: "n-fc", DestinationNodeID: "n-sc", CutoffAt: cutoff, DepartsAt: departs, ArrivesAt: arrives,
			CapacityPackages: capacity,
		}
		if !reflect.DeepEqual(evs, []shared.Event{wantEv}) {
			t.Fatalf("Schedule events %#v, want %#v", evs, wantEv)
		}
		h := &dmHarness{d: d, m: dmModel{capacity: capacity, state: StateScheduled, version: 1}, cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){
			"book": h.book, "book2": h.book, "book3": h.book, "release": h.release, "capacity": h.changeCapacity, "capacity2": h.changeCapacity, "close": h.closeIt,
			"depart": h.depart, "arrive": h.arrive, "cancel": h.cancel,
		}, h.check, h.states)
	})
}

// TestDepartureModelProp drives a Departure through random commands (book around the cutoff
// boundary, release, change capacity to every boundary, close, depart, arrive, cancel with valid and
// invalid reasons), including every command that is illegal in the current state, against an
// independent model: every error (errors.Is), every event (exact value, version and UTC instant),
// every getter, the snapshot and Restore(Snapshot) are compared after each step.
func TestDepartureModelProp(t *testing.T) {
	runDepartureModel(t, nil)
}

// TestDepartureModelPropCoverage runs the same harness and fails unless every action, every
// accepted and refused outcome and every non-initial state was reached. It runs at rapid's
// default 100 checks under go test and gremlins, so it pools three runs.
func TestDepartureModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runDepartureModel(t, cov)
	}
	cov.require(t, []string{
		"ok:book", "err:book:state", "err:book:cutoff", "err:book:full",
		"ok:release", "ok:release:cancelled", "err:release:state", "err:release:empty",
		"ok:capacity", "ok:capacity:same", "err:capacity:state", "err:capacity:range", "err:capacity:below",
		"ok:close", "err:close:state", "ok:depart", "err:depart:state", "ok:arrive", "err:arrive:state",
		"ok:cancel", "err:cancel:state", "err:cancel:reason",
	}, []string{
		string(StateClosed), string(StateDeparted), string(StateArrived), string(StateCancelled), "full", "cancelled-with-bookings",
	})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}
