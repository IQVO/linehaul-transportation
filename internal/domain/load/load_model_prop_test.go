package load

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var (
	lmT0   = time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)
	lmZone = time.FixedZone("BRT", -3*60*60)
	// lmTypes are the node types a departure may join; the model writes the drawn one as a literal.
	lmTypes = []network.NodeType{network.FulfillmentCenter, network.SortationCenter, network.DeliveryStation, network.AirHub}
)

// lmTracking is a tracking number with the validity the documented rule gives it (1 to 64
// characters, trimmed, no control characters), stated here and not derived from shared.ValidTextN.
type lmTracking struct {
	v     string
	valid bool
}

var lmTrackings = []lmTracking{
	{"TN1", true}, {"TN2", true}, {"TN3", true}, {"TN4", true}, {strings.Repeat("x", 64), true},
	{"", false}, {" TN1", false}, {"TN1 ", false}, {"nul\x00", false}, {strings.Repeat("x", 65), false},
}

// lmSpec is the departure a load is opened on: the identity the model expects the load to copy.
type lmSpec struct {
	kind                 departure.Kind
	originType, destType network.NodeType
	capacity             int
}

// lmModel is the oracle of one Load: the package list, the state, the version and the instants.
type lmModel struct {
	state      State
	packages   []string
	version    int64
	departedAt time.Time
	arrivedAt  time.Time
}

type lmView struct {
	ID          ID
	DepartureID departure.ID
	Kind        departure.Kind
	State       State
	Capacity    int
	Count       int
	Version     int64
	Active      bool
}

type lmHarness struct {
	l   *Load
	sp  lmSpec
	m   lmModel
	cov *modelCoverage
}

func lmDrawAt(t *rapid.T) time.Time {
	at := lmT0.Add(time.Duration(rapid.IntRange(0, 600).Draw(t, "atMin")) * time.Minute)
	if rapid.Bool().Draw(t, "atZoned") {
		at = at.In(lmZone)
	}
	return at
}

// lmDepState draws the departure state the use case passes in: SCHEDULED most of the time.
func lmDepState(t *rapid.T) departure.State {
	return rapid.SampledFrom([]departure.State{
		departure.StateScheduled, departure.StateScheduled, departure.StateScheduled, departure.StateClosed, departure.StateCancelled, departure.StateDeparted,
	}).Draw(t, "depState")
}

func lmDeparture(t *rapid.T, sp lmSpec) *departure.Departure {
	d, _, err := departure.Schedule(departure.Spec{
		ID: "dep-1", LaneID: "lane-1", Kind: sp.kind, OriginNodeID: "n-a", DestinationNodeID: "n-b",
		OriginType: sp.originType, DestinationType: sp.destType,
		CutoffAt: lmT0.Add(time.Hour), DepartsAt: lmT0.Add(2 * time.Hour), ArrivesAt: lmT0.Add(5 * time.Hour), CapacityPackages: sp.capacity,
	}, true, lmT0)
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	return d
}

func (h *lmHarness) refused(t *rapid.T, label string, want, got error) {
	if !errors.Is(got, want) {
		t.Fatalf("%s: err = %v, want %v (model %+v)", label, got, want, h.m)
	}
	h.cov.ran("err:" + label)
}

func (h *lmHarness) accepted(t *rapid.T, label string, got error, evs, want []shared.Event) {
	if got != nil {
		t.Fatalf("%s: unexpected error %v (model %+v)", label, got, h.m)
	}
	if !reflect.DeepEqual(evs, want) {
		t.Fatalf("%s: events %#v, want %#v", label, evs, want)
	}
	h.cov.ran("ok:" + label)
}

func (h *lmHarness) contains(tn string) bool {
	for _, p := range h.m.packages {
		if p == tn {
			return true
		}
	}
	return false
}

// predictAdd applies AddPackage's documented rule order: the tracking number, the states, already
// on this load, on another active load, the capacity snapshot.
func (h *lmHarness) predictAdd(tn lmTracking, other bool, ds departure.State) (string, error) {
	switch {
	case !tn.valid:
		return "add:invalid", shared.ErrValidation
	case h.m.state != StateOpen || ds != departure.StateScheduled:
		return "add:state", shared.ErrIllegalTransition
	case h.contains(tn.v):
		return "add:again", nil
	case other:
		return "add:elsewhere", ErrPackageAlreadyLoaded
	case len(h.m.packages) >= h.sp.capacity:
		return "add:full", ErrLoadOverCapacity
	}
	return "add", nil
}

func (h *lmHarness) add(t *rapid.T) {
	tn := rapid.SampledFrom(lmTrackings).Draw(t, "tracking")
	other := rapid.IntRange(0, 3).Draw(t, "otherActive") == 0
	ds := lmDepState(t)
	label, want := h.predictAdd(tn, other, ds)
	added, err := h.l.AddPackage(tn.v, other, ds)
	switch {
	case want != nil:
		h.refused(t, label, want, err)
		if added {
			t.Fatalf("%s: a refused AddPackage reported added", label)
		}
	case added != (label == "add"):
		t.Fatalf("%s: added = %v", label, added)
	default:
		h.accepted(t, label, err, nil, nil)
		if added {
			h.m.packages = append(h.m.packages, tn.v)
			h.m.version++
		}
	}
}

func (h *lmHarness) header(at time.Time) shared.Header {
	return shared.Header{Version: h.m.version, At: at.UTC()}
}

func (h *lmHarness) closeIt(t *rapid.T) {
	ds := lmDepState(t)
	at := lmDrawAt(t)
	evs, err := h.l.Close(ds, at)
	switch {
	case h.m.state != StateOpen:
		h.refused(t, "close:state", shared.ErrIllegalTransition, err)
	case ds != departure.StateScheduled:
		h.refused(t, "close:depstate", shared.ErrIllegalTransition, err)
	default:
		h.m.state = StateClosed
		h.m.version++
		h.accepted(t, "close", err, evs, []shared.Event{LoadClosed{Header: h.header(at), LoadID: "load-1", DepartureID: "dep-1", PackageCount: len(h.m.packages)}})
		return
	}
	if evs != nil {
		t.Fatalf("a refused Close raised %v", evs)
	}
}

// trackingsOf returns the event's tracking numbers after proving that writing to them does not
// reach the aggregate (the event carries a copy).
func (h *lmHarness) aliasCheck(t *rapid.T, evs []shared.Event) {
	var tns []string
	switch e := evs[0].(type) {
	case LoadDeparted:
		tns = e.TrackingNumbers
	case LoadArrived:
		tns = e.TrackingNumbers
	}
	if len(tns) > 0 {
		tns[0] = "MUTATED"
		if got := h.l.Snapshot().TrackingNumbers; got[0] == "MUTATED" {
			t.Fatal("the event shares its tracking numbers with the load")
		}
		tns[0] = h.m.packages[0]
	}
}

func (h *lmHarness) dispatch(t *rapid.T) {
	at := lmDrawAt(t)
	evs, err := h.l.Dispatch(at)
	if h.m.state != StateClosed {
		h.refused(t, "dispatch:state", shared.ErrIllegalTransition, err)
		if evs != nil {
			t.Fatalf("a refused Dispatch raised %v", evs)
		}
		return
	}
	h.m.state, h.m.departedAt = StateDeparted, at.UTC()
	h.m.version++
	h.accepted(t, "dispatch", err, evs, []shared.Event{LoadDeparted{
		Header: h.header(at), LoadID: "load-1", DepartureID: "dep-1", OriginNodeID: "n-a", TrackingNumbers: append([]string{}, h.m.packages...),
		DepartedAt: at.UTC(), DepartureKind: h.sp.kind, NodeType: h.sp.originType,
	}})
	h.aliasCheck(t, evs)
}

func (h *lmHarness) receive(t *rapid.T) {
	at := lmDrawAt(t)
	evs, err := h.l.Receive(at)
	if h.m.state != StateDeparted {
		h.refused(t, "receive:state", shared.ErrIllegalTransition, err)
		if evs != nil {
			t.Fatalf("a refused Receive raised %v", evs)
		}
		return
	}
	h.m.state, h.m.arrivedAt = StateArrived, at.UTC()
	h.m.version++
	h.accepted(t, "receive", err, evs, []shared.Event{LoadArrived{
		Header: h.header(at), LoadID: "load-1", DepartureID: "dep-1", DestinationNodeID: "n-b", TrackingNumbers: append([]string{}, h.m.packages...),
		ArrivedAt: at.UTC(), DepartureKind: h.sp.kind, NodeType: h.sp.destType,
	}})
	h.aliasCheck(t, evs)
}

func (h *lmHarness) wantSnapshot() Snapshot {
	return Snapshot{
		ID: "load-1", DepartureID: "dep-1", Kind: h.sp.kind, OriginNodeID: "n-a", DestinationNodeID: "n-b",
		OriginType: h.sp.originType, DestinationType: h.sp.destType, CapacityPackages: h.sp.capacity,
		TrackingNumbers: append([]string{}, h.m.packages...), State: h.m.state, DepartedAt: h.m.departedAt, ArrivedAt: h.m.arrivedAt,
		Version: h.m.version,
	}
}

func lmRezone(s Snapshot) Snapshot {
	for _, p := range []*time.Time{&s.DepartedAt, &s.ArrivedAt} {
		if !p.IsZero() {
			*p = p.In(lmZone)
		}
	}
	return s
}

// check is the invariant action: getters, the persisted form (a copy: writing to it changes
// nothing) and Restore of the re-zoned snapshot all equal the model; the package count never
// exceeds the capacity snapshot.
func (h *lmHarness) check(t *rapid.T) {
	wantView := lmView{
		ID: "load-1", DepartureID: "dep-1", Kind: h.sp.kind, State: h.m.state, Capacity: h.sp.capacity, Count: len(h.m.packages),
		Version: h.m.version, Active: h.m.state == StateOpen || h.m.state == StateClosed,
	}
	l := h.l
	if got := (lmView{l.ID(), l.DepartureID(), l.Kind(), l.State(), l.Capacity(), l.PackageCount(), l.Version(), l.Active()}); got != wantView {
		t.Fatalf("getters %+v, model %+v", got, wantView)
	}
	want := h.wantSnapshot()
	snap := l.Snapshot()
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("snapshot %+v, model %+v", snap, want)
	}
	if len(h.m.packages) > h.sp.capacity {
		t.Fatalf("%d packages on a load of capacity %d", len(h.m.packages), h.sp.capacity)
	}
	if len(snap.TrackingNumbers) > 0 {
		snap.TrackingNumbers[0] = "MUTATED"
		if !reflect.DeepEqual(l.Snapshot(), want) {
			t.Fatal("the snapshot shares its tracking numbers with the load")
		}
	}
	in := lmRezone(want)
	back, err := Restore(in)
	if err != nil {
		t.Fatalf("a reachable load does not restore: %v (%+v)", err, want)
	}
	if got := back.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Restore(Snapshot) = %+v, want %+v", got, want)
	}
	if len(in.TrackingNumbers) > 0 {
		in.TrackingNumbers[0] = "MUTATED"
		if back.Snapshot().TrackingNumbers[0] == "MUTATED" {
			t.Fatal("Restore keeps the caller's tracking number slice")
		}
	}
}

func (h *lmHarness) states() []string {
	out := []string{string(h.m.state)}
	if h.sp.capacity > 0 && len(h.m.packages) == h.sp.capacity {
		out = append(out, "full")
	}
	return out
}

// openRefusals tries OpenLoad with at most one fault (an invalid load id, a departure that is not
// SCHEDULED, a departure that already has a load) and checks the documented error.
func lmOpenRefusals(t *rapid.T, d *departure.Departure, cov *modelCoverage) {
	fault := rapid.IntRange(0, 3).Draw(t, "openFault")
	if fault == 0 {
		return
	}
	id, hasLoad, dd := ID("load-1"), false, d
	var want error
	var label string
	switch fault {
	case 1:
		id, want, label = "bad id", shared.ErrValidation, "open:id"
	case 2:
		dd = lmDeparture(t, lmSpec{kind: departure.KindLinehaul, originType: network.SortationCenter, destType: network.DeliveryStation, capacity: 1})
		if rapid.Bool().Draw(t, "closedOrCancelled") {
			_ = dd.Close()
		} else if _, err := dd.Cancel("planner", lmT0); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		want, label = shared.ErrIllegalTransition, "open:state"
	default:
		hasLoad, want, label = true, ErrLoadAlreadyExists, "open:exists"
	}
	l, err := Open(id, dd, hasLoad)
	if l != nil || !errors.Is(err, want) {
		t.Fatalf("%s: Open = %v, %v; want nil, %v", label, l, err, want)
	}
	cov.ran("err:" + label)
}

func runLoadModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(t *rapid.T) {
		sp := lmSpec{
			kind:       rapid.SampledFrom([]departure.Kind{departure.KindPickup, departure.KindLinehaul, departure.KindAir}).Draw(t, "kind"),
			originType: rapid.SampledFrom(lmTypes).Draw(t, "originType"),
			destType:   rapid.SampledFrom(lmTypes).Draw(t, "destType"),
			capacity:   rapid.SampledFrom([]int{0, 1, 2, 3, 4}).Draw(t, "capacity"),
		}
		d := lmDeparture(t, sp)
		lmOpenRefusals(t, d, cov)
		l, err := Open("load-1", d, false)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		h := &lmHarness{l: l, sp: sp, m: lmModel{state: StateOpen, packages: []string{}, version: 1}, cov: cov}
		cov.repeat(t, map[string]func(*rapid.T){
			"add": h.add, "add2": h.add, "add3": h.add, "close": h.closeIt, "dispatch": h.dispatch, "receive": h.receive,
		}, h.check, h.states)
	})
}

// TestLoadModelProp drives a Load (opened on a departure of any kind and node types, capacity 0 to
// 4, after a refused OpenLoad) through AddPackage / Close / Dispatch / Receive with random repository
// answers and departure states, including every command that is illegal in the state, against an
// independent model: every error (errors.Is), every event (exact value), every getter, the
// snapshot and Restore(Snapshot) are compared after each step; events and snapshots are copies.
func TestLoadModelProp(t *testing.T) {
	runLoadModel(t, nil)
}

// TestLoadModelPropCoverage runs the same harness, pooling three runs at rapid's default 100
// checks, and fails unless every action, every accepted and refused outcome and every non-initial
// state was reached.
func TestLoadModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	for range 3 {
		runLoadModel(t, cov)
	}
	cov.require(t, []string{
		"err:open:id", "err:open:state", "err:open:exists",
		"ok:add", "ok:add:again", "err:add:invalid", "err:add:state", "err:add:elsewhere", "err:add:full",
		"ok:close", "err:close:state", "err:close:depstate", "ok:dispatch", "err:dispatch:state", "ok:receive", "err:receive:state",
	}, []string{string(StateClosed), string(StateDeparted), string(StateArrived), "full"})
	t.Logf("outcomes %v states %v", cov.actions, cov.states)
}
