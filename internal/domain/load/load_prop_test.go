package load

import (
	"errors"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var propT0 = time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)

func propDeparture(t *rapid.T, capacity int) *departure.Departure {
	d, _, err := departure.Schedule(departure.Spec{
		ID: "dep-1", LaneID: "lane-1", Kind: departure.KindLinehaul, OriginNodeID: "n-a", DestinationNodeID: "n-b",
		OriginType: network.SortationCenter, DestinationType: network.DeliveryStation,
		CutoffAt: propT0.Add(time.Hour), DepartsAt: propT0.Add(2 * time.Hour), ArrivesAt: propT0.Add(5 * time.Hour), CapacityPackages: capacity,
	}, true, propT0)
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	return d
}

type propTracking struct {
	v     string
	valid bool
}

var propTrackings = []propTracking{{"TN1", true}, {"TN2", true}, {"TN3", true}, {"TN4", true}, {"", false}, {" TN1", false}, {"nul\x00", false}}

// loadModel is the oracle of one Load: the package set, the state and the order in which AddPackage
// applies its rules (validity, state, already on this load, on another load, capacity).
type loadModel struct {
	l        *Load
	state    State
	capacity int
	packages []string
	version  int64
}

func (m *loadModel) add(t *rapid.T) {
	tn := rapid.SampledFrom(propTrackings).Draw(t, "tracking")
	other := rapid.Bool().Draw(t, "otherActive")
	depState := rapid.SampledFrom([]departure.State{departure.StateScheduled, departure.StateScheduled, departure.StateClosed, departure.StateCancelled}).Draw(t, "depState")
	added, err := m.l.AddPackage(tn.v, other, depState)
	switch {
	case !tn.valid:
		propWant(t, "AddPackage invalid", err, shared.ErrValidation)
	case m.state != StateOpen || depState != departure.StateScheduled:
		propWant(t, "AddPackage state", err, shared.ErrIllegalTransition)
	case slices.Contains(m.packages, tn.v):
		if added || err != nil {
			t.Fatalf("AddPackage of a package already on the load: added=%v err=%v, want false, nil", added, err)
		}
	case other:
		propWant(t, "AddPackage elsewhere", err, ErrPackageAlreadyLoaded)
	case len(m.packages) >= m.capacity:
		propWant(t, "AddPackage full", err, ErrLoadOverCapacity)
	default:
		if !added || err != nil {
			t.Fatalf("AddPackage: added=%v err=%v", added, err)
		}
		m.packages = append(m.packages, tn.v)
		m.version++
	}
}

func propWant(t *rapid.T, name string, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", name, err, want)
	}
}

func (m *loadModel) closeIt(t *rapid.T) {
	depState := rapid.SampledFrom([]departure.State{departure.StateScheduled, departure.StateScheduled, departure.StateClosed}).Draw(t, "depState")
	evs, err := m.l.Close(depState, propT0)
	if m.state != StateOpen || depState != departure.StateScheduled {
		propWant(t, "Close", err, shared.ErrIllegalTransition)
		return
	}
	if err != nil || len(evs) != 1 || evs[0].EventName() != "LoadClosed" {
		t.Fatalf("Close: evs=%v err=%v", evs, err)
	}
	m.state = StateClosed
	m.version++
}

func (m *loadModel) dispatch(t *rapid.T) {
	evs, err := m.l.Dispatch(propT0)
	if m.state != StateClosed {
		propWant(t, "Dispatch", err, shared.ErrIllegalTransition)
		return
	}
	ev, ok := evs[0].(LoadDeparted)
	if err != nil || len(evs) != 1 || !ok || !slices.Equal(ev.TrackingNumbers, m.packages) {
		t.Fatalf("Dispatch: evs=%v err=%v, want LoadDeparted with %v", evs, err, m.packages)
	}
	m.state = StateDeparted
	m.version++
}

func (m *loadModel) receive(t *rapid.T) {
	evs, err := m.l.Receive(propT0)
	if m.state != StateDeparted {
		propWant(t, "Receive", err, shared.ErrIllegalTransition)
		return
	}
	ev, ok := evs[0].(LoadArrived)
	if err != nil || len(evs) != 1 || !ok || !slices.Equal(ev.TrackingNumbers, m.packages) {
		t.Fatalf("Receive: evs=%v err=%v, want LoadArrived with %v", evs, err, m.packages)
	}
	m.state = StateArrived
	m.version++
}

// check: state, package count (never above the capacity snapshot), version and Active() match the
// model, and the persisted form restores unchanged.
func (m *loadModel) check(t *rapid.T) {
	l := m.l
	if l.State() != m.state || l.PackageCount() != len(m.packages) || l.Version() != m.version || l.Capacity() != m.capacity {
		t.Fatalf("load state=%s packages=%d v=%d, model state=%s packages=%v v=%d", l.State(), l.PackageCount(), l.Version(), m.state, m.packages, m.version)
	}
	if l.PackageCount() > l.Capacity() {
		t.Fatalf("%d packages on a load of capacity %d", l.PackageCount(), l.Capacity())
	}
	if l.Active() != (m.state == StateOpen || m.state == StateClosed) {
		t.Fatalf("Active() = %v in state %s", l.Active(), m.state)
	}
	snap := l.Snapshot()
	back, err := Restore(snap)
	if err != nil {
		t.Fatalf("a reachable load does not restore: %v (snapshot %+v)", err, snap)
	}
	if got := back.Snapshot(); !slices.Equal(got.TrackingNumbers, snap.TrackingNumbers) || got.State != snap.State || got.Version != snap.Version ||
		!got.DepartedAt.Equal(snap.DepartedAt) || !got.ArrivedAt.Equal(snap.ArrivedAt) {
		t.Fatalf("snapshot round trip changed the load: %+v -> %+v", snap, got)
	}
}

// TestLoadModelProp drives a Load through AddPackage / Close / Dispatch / Receive with random
// repository answers and departure states against the documented rules, including the capacity
// snapshot bound and the idempotent re-add.
func TestLoadModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		capacity := rapid.IntRange(0, 4).Draw(t, "capacity")
		l, err := Open("load-1", propDeparture(t, capacity), false)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		m := &loadModel{l: l, state: StateOpen, capacity: capacity, packages: []string{}, version: 1}
		t.Repeat(map[string]func(*rapid.T){
			"add": m.add, "add2": m.add, "close": m.closeIt, "dispatch": m.dispatch, "receive": m.receive, "": m.check,
		})
	})
}
