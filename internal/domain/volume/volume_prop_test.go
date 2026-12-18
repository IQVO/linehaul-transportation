package volume

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

var propNow = time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)

// propID is an id with the validity the documented rule gives it (1 to 64 of A-Za-z0-9._:-, starting
// alphanumeric); stated here, not derived from shared.ValidID.
type propID struct {
	v     string
	valid bool
}

var propIDs = []propID{
	{"dep-1", true}, {"dep-2", true}, {"n-1", true}, {"o:1.x_y", true},
	{"", false}, {"bad id", false}, {"-lead", false}, {"nul\x00", false},
}

var propTrackings = []propID{{"TN1", true}, {"TN2", true}, {"TN3", true}, {"", false}, {" TN1", false}, {"tab\t", false}}

// volModel is the oracle of one ExpectedVolume: the state, booking and tracking numbers the
// documented rules (ADR 0002 A13 to A18) say it must hold after every event.
type volModel struct {
	v         *ExpectedVolume
	state     State
	releaseNo int
	bookedOn  departure.ID
	trackings []string
}

// id draws a valid id four times out of five, so that commands carrying several ids still reach the
// state rules often enough, and an invalid one the rest of the time.
func (m *volModel) id(t *rapid.T, label string) propID {
	if rapid.IntRange(0, 4).Draw(t, label+"Valid") > 0 {
		return rapid.SampledFrom(propIDs[:4]).Draw(t, label)
	}
	return rapid.SampledFrom(propIDs[4:]).Draw(t, label)
}

// facts draws the order-sourcing facts: all valid three times out of four, otherwise each field on
// its own (valid or not) and a group number that may be 0.
func (m *volModel) facts(t *rapid.T) (order, node, dep propID, group int) {
	if rapid.IntRange(0, 3).Draw(t, "allValid") > 0 {
		return propIDs[0], propIDs[2], propIDs[1], rapid.IntRange(1, 3).Draw(t, "group")
	}
	return m.id(t, "order"), m.id(t, "node"), m.id(t, "dep"), rapid.IntRange(0, 3).Draw(t, "group")
}

func propWantValidation(t *rapid.T, name string, err error) {
	if !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("%s: err = %v, want a validation error", name, err)
	}
}

func propWantIllegal(t *rapid.T, name string, err error) {
	if !errors.Is(err, shared.ErrIllegalTransition) {
		t.Fatalf("%s: err = %v, want an illegal transition", name, err)
	}
}

func propFacts(order, node, dep propID, group int) Facts {
	return Facts{OrderID: order.v, GroupNo: group, NodeID: node.v, DepartureID: departure.ID(dep.v)}
}

func (m *volModel) release(t *rapid.T) {
	order, node, dep, group := m.facts(t)
	// around the stored release number, so equal, older and newer releases are all common
	no := rapid.SampledFrom([]int{m.releaseNo - 1, m.releaseNo, m.releaseNo, m.releaseNo + 1, 1, 2, 3}).Draw(t, "releaseNo")
	got, err := m.v.Release(propFacts(order, node, dep, group), no)
	switch {
	case !order.valid || !node.valid || !dep.valid || group < 1:
		propWantValidation(t, "Release facts", err)
	case no < 1:
		propWantValidation(t, "Release releaseNo", err)
	case (m.state != StateUnknown && m.state != StateReleased) || no < m.releaseNo:
		if err != nil || got {
			t.Fatalf("Release ignored case: got=%v err=%v, want false, nil", got, err)
		}
	default:
		if err != nil || !got {
			t.Fatalf("Release: got=%v err=%v", got, err)
		}
		m.state, m.releaseNo = StateReleased, no
	}
}

func (m *volModel) reassign(t *rapid.T) {
	node := m.id(t, "toNode")
	got, err := m.v.Reassign(node.v)
	switch {
	case !node.valid:
		propWantValidation(t, "Reassign", err)
	case m.state != StateReleased:
		if err != nil || got {
			t.Fatalf("Reassign off RELEASED: got=%v err=%v, want false, nil", got, err)
		}
	default:
		if err != nil || !got || m.v.PlannedDepartureID() != "" {
			t.Fatalf("Reassign: got=%v err=%v planned=%q", got, err, m.v.PlannedDepartureID())
		}
	}
}

// cancel is idempotent: the first call on a live row changes it, a repeat changes nothing.
func (m *volModel) cancel(t *rapid.T) {
	got := m.v.Cancel()
	if got != (m.state != StateCancelled) {
		t.Fatalf("Cancel from %s returned %v", m.state, got)
	}
	m.state = StateCancelled
}

func (m *volModel) lock(t *rapid.T) {
	order, node, dep, group := m.facts(t)
	need, err := m.v.Lock(propFacts(order, node, dep, group))
	switch {
	case !order.valid || !node.valid || !dep.valid || group < 1:
		propWantValidation(t, "Lock facts", err)
	default:
		want := m.state != StateCancelled && m.state != StateBooked
		if err != nil || need != want {
			t.Fatalf("Lock from %s: need=%v err=%v, want need=%v", m.state, need, err, want)
		}
	}
}

func (m *volModel) book(t *rapid.T) {
	on := m.id(t, "on")
	err := m.v.Book(departure.ID(on.v))
	switch {
	case m.state == StateBooked || m.state == StateCancelled:
		propWantIllegal(t, "Book", err)
	case !on.valid:
		propWantValidation(t, "Book id", err)
	default:
		if err != nil {
			t.Fatalf("Book: %v", err)
		}
		m.state, m.bookedOn = StateBooked, departure.ID(on.v)
	}
}

func (m *volModel) rebook(t *rapid.T) {
	from, to := m.id(t, "from"), m.id(t, "to")
	evs, err := m.v.Rebook(departure.ID(from.v), departure.ID(to.v), propNow)
	switch {
	case m.state == StateCancelled || (m.state == StateBooked && m.bookedOn != departure.ID(from.v)):
		propWantIllegal(t, "Rebook", err)
	case !from.valid || !to.valid:
		propWantValidation(t, "Rebook ids", err)
	default:
		if err != nil || len(evs) != 1 || evs[0].EventName() != "BookingMoved" {
			t.Fatalf("Rebook: evs=%v err=%v", evs, err)
		}
		m.state, m.bookedOn = StateBooked, departure.ID(to.v)
	}
}

func (m *volModel) fail(t *rapid.T) {
	on := m.id(t, "on")
	reason := rapid.SampledFrom([]Reason{ReasonDepartureCancelled, ReasonDepartureClosed, ReasonDepartureFull, ReasonDepartureUnknown, "", "OTHER"}).Draw(t, "reason")
	evs, err := m.v.Fail(departure.ID(on.v), reason, propNow)
	switch {
	case m.state == StateCancelled:
		propWantIllegal(t, "Fail", err)
	case !on.valid || reason == "" || reason == "OTHER":
		propWantValidation(t, "Fail args", err)
	default:
		if err != nil || len(evs) != 1 || evs[0].EventName() != "BookingFailed" {
			t.Fatalf("Fail: evs=%v err=%v", evs, err)
		}
		m.state, m.bookedOn = StateFailed, ""
	}
}

// tracking is idempotent: adding a known number changes nothing and reports false.
func (m *volModel) addTracking(t *rapid.T) {
	tn := rapid.SampledFrom(propTrackings).Draw(t, "tn")
	got, err := m.v.AddTracking(tn.v)
	switch {
	case !tn.valid:
		propWantValidation(t, "AddTracking", err)
	case slices.Contains(m.trackings, tn.v):
		if err != nil || got {
			t.Fatalf("AddTracking of a known number: got=%v err=%v", got, err)
		}
	default:
		if err != nil || !got {
			t.Fatalf("AddTracking: got=%v err=%v", got, err)
		}
		m.trackings = append(m.trackings, tn.v)
	}
}

func (m *volModel) removeTracking(t *rapid.T) {
	tn := rapid.SampledFrom(propTrackings).Draw(t, "tn")
	got := m.v.RemoveTracking(tn.v)
	if got != slices.Contains(m.trackings, tn.v) {
		t.Fatalf("RemoveTracking(%q) = %v, model %v", tn.v, got, m.trackings)
	}
	if i := slices.Index(m.trackings, tn.v); i >= 0 {
		m.trackings = slices.Delete(m.trackings, i, i+1)
	}
}

// check: the row matches the model, and every reachable row persists and restores unchanged (a row
// the aggregate can reach but Restore refuses would be unreadable after the next save).
func (m *volModel) check(t *rapid.T) {
	v := m.v
	if v.State() != m.state || v.BookedOn() != m.bookedOn || !reflect.DeepEqual(append([]string{}, v.TrackingNumbers()...), append([]string{}, m.trackings...)) {
		t.Fatalf("row state=%s bookedOn=%q trackings=%v, model %+v", v.State(), v.BookedOn(), v.TrackingNumbers(), m)
	}
	if (v.State() == StateBooked) != (v.BookedOn() != "") && v.State() != StateCancelled {
		t.Fatalf("BOOKED and a booking departure disagree: state %s bookedOn %q", v.State(), v.BookedOn())
	}
	snap := v.Snapshot()
	if snap.Version == 0 {
		// A row nothing changed yet is a new row (version 0): the first Save creates it at version 1.
		if v.State() != StateUnknown || len(m.trackings) != 0 {
			t.Fatalf("a changed row still has version 0: %+v", snap)
		}
		return
	}
	back, err := Restore(snap)
	if err != nil {
		t.Fatalf("a reachable row does not restore: %v (snapshot %+v)", err, snap)
	}
	if !reflect.DeepEqual(back.Snapshot(), snap) {
		t.Fatalf("snapshot round trip changed the row: %+v -> %+v", snap, back.Snapshot())
	}
}

// TestExpectedVolumeModelProp drives one expected-volume row through random order-sourcing and
// shipping events (valid and invalid ids) against the documented rules.
func TestExpectedVolumeModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		v, err := Unknown("as-1")
		if err != nil {
			t.Fatalf("Unknown: %v", err)
		}
		m := &volModel{v: v, state: StateUnknown}
		t.Repeat(map[string]func(*rapid.T){
			"release": m.release, "reassign": m.reassign, "cancel": m.cancel, "lock": m.lock, "book": m.book,
			"rebook": m.rebook, "fail": m.fail, "addTracking": m.addTracking, "removeTracking": m.removeTracking, "": m.check,
		})
	})
}

// TestAddTrackingRespectsTheBound: a row never keeps more than MaxTrackingNumbers numbers and the
// refusal past the bound is a validation error that changes nothing. (A plain loop, not rapid: the
// bound is one fixed number and 1000 inserts per generated case would only slow `make prop`.)
func TestAddTrackingRespectsTheBound(t *testing.T) {
	v, err := Unknown("as-1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxTrackingNumbers+3; i++ {
		got, err := v.AddTracking(fmt.Sprintf("T%d", i))
		if i < MaxTrackingNumbers {
			if !got || err != nil {
				t.Fatalf("number %d refused: %v", i, err)
			}
			continue
		}
		if got || !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("number %d past the bound: got=%v err=%v", i, got, err)
		}
	}
	if n := len(v.TrackingNumbers()); n != MaxTrackingNumbers {
		t.Fatalf("kept %d numbers, want %d", n, MaxTrackingNumbers)
	}
}
