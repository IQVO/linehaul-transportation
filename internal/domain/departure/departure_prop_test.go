package departure

import (
	"errors"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// reasonCase is a cancellation reason with the validity the documented rule gives it: 1 to 200
// characters, trimmed, no control characters. The expected outcome is stated here, not derived by
// calling shared.ValidText, so the property does not restate the code under test.
type reasonCase struct {
	text  string
	valid bool
}

func propReasons() []reasonCase {
	return []reasonCase{
		{"planner", true}, {"weather closure", true}, {strings.Repeat("x", 200), true}, {"é", true},
		{"", false}, {" padded", false}, {"padded ", false}, {"tab\there", false}, {"nul\x00", false},
		{strings.Repeat("x", 201), false}, {"   ", false}, {"del\x7f", false},
	}
}

// depModel is the oracle of one Departure: the counts, state and version the documented rules say
// it must have after every command.
type depModel struct {
	d        *Departure
	capacity int
	booked   int
	state    State
	version  int64
	cutoff   time.Time
}

// bumped asserts a command succeeded and counts the version bump; a refused command is checked with
// propWant and must change nothing (check, run after every action, verifies "changed nothing").
func (m *depModel) bumped(t *rapid.T, name string, err error) {
	if err != nil {
		t.Fatalf("%s: unexpected error %v (model %+v)", name, err, m)
	}
	m.version++
}

func propWant(t *rapid.T, name string, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", name, err, want)
	}
}

func (m *depModel) book(t *rapid.T) {
	now := m.cutoff.Add(time.Duration(rapid.IntRange(-120, 120).Draw(t, "bookOffsetMin")) * time.Minute)
	evs, err := m.d.Book(now)
	switch {
	case m.state != StateScheduled || now.After(m.cutoff):
		propWant(t, "Book closed", err, ErrDepartureClosed)
	case m.booked >= m.capacity:
		propWant(t, "Book full", err, ErrDepartureFull)
	default:
		m.bumped(t, "Book", err)
		m.booked++
		propCapEvent(t, evs, m)
	}
}

func (m *depModel) release(t *rapid.T) {
	evs, err := m.d.Release(t0)
	switch {
	case m.state != StateScheduled && m.state != StateCancelled, m.booked == 0:
		propWant(t, "Release", err, shared.ErrIllegalTransition)
	case m.state == StateCancelled:
		m.bumped(t, "Release on cancelled", err)
		m.booked--
		if len(evs) != 0 {
			t.Fatalf("Release on a cancelled departure raised %d events, want none (A15)", len(evs))
		}
	default:
		m.bumped(t, "Release", err)
		m.booked--
		propCapEvent(t, evs, m)
	}
}

func (m *depModel) changeCapacity(t *rapid.T) {
	c := rapid.OneOf(rapid.IntRange(-2, 12), rapid.SampledFrom([]int{shared.MaxInt32, shared.MaxInt32 + 1, -1 << 40})).Draw(t, "capacity")
	evs, err := m.d.ChangeCapacity(c, t0)
	switch {
	case m.state != StateScheduled:
		propWant(t, "ChangeCapacity state", err, shared.ErrIllegalTransition)
	case c < 0 || c > shared.MaxInt32:
		propWant(t, "ChangeCapacity range", err, shared.ErrValidation)
	case c < m.booked:
		propWant(t, "ChangeCapacity below booked", err, ErrDepartureFull)
	case c == m.capacity:
		if err != nil || len(evs) != 0 {
			t.Fatalf("same capacity: evs=%d err=%v, want a silent no-op", len(evs), err)
		}
	default:
		m.bumped(t, "ChangeCapacity", err)
		m.capacity = c
		propCapEvent(t, evs, m)
	}
}

func (m *depModel) closeIt(t *rapid.T) {
	err := m.d.Close()
	if m.state != StateScheduled {
		propWant(t, "Close", err, shared.ErrIllegalTransition)
		return
	}
	m.bumped(t, "Close", err)
	m.state = StateClosed
}

func (m *depModel) depart(t *rapid.T) {
	evs, err := m.d.RecordDeparture(t0)
	if m.state != StateClosed {
		propWant(t, "RecordDeparture", err, shared.ErrIllegalTransition)
		return
	}
	m.bumped(t, "RecordDeparture", err)
	m.state = StateDeparted
	propOneEvent(t, evs, "DepartureDeparted", m.version)
}

func (m *depModel) arrive(t *rapid.T) {
	evs, err := m.d.RecordArrival(t0)
	if m.state != StateDeparted {
		propWant(t, "RecordArrival", err, shared.ErrIllegalTransition)
		return
	}
	m.bumped(t, "RecordArrival", err)
	m.state = StateArrived
	propOneEvent(t, evs, "DepartureArrived", m.version)
}

func (m *depModel) cancel(t *rapid.T) {
	rc := rapid.SampledFrom(propReasons()).Draw(t, "reason")
	evs, err := m.d.Cancel(rc.text, t0)
	switch {
	case m.state != StateScheduled:
		propWant(t, "Cancel state", err, shared.ErrIllegalTransition)
	case !rc.valid:
		propWant(t, "Cancel reason", err, shared.ErrValidation)
	default:
		m.bumped(t, "Cancel", err)
		m.state = StateCancelled
		propOneEvent(t, evs, "DepartureCancelled", m.version)
	}
}

func propOneEvent(t *rapid.T, evs []shared.Event, name string, version int64) {
	if len(evs) != 1 || evs[0].EventName() != name || evs[0].AggregateVersion() != version {
		t.Fatalf("events = %v, want one %s at version %d", evs, name, version)
	}
}

func propCapEvent(t *rapid.T, evs []shared.Event, m *depModel) {
	propOneEvent(t, evs, "DepartureCapacityChanged", m.version)
	e, ok := evs[0].(DepartureCapacityChanged)
	if !ok || e.CapacityPackages != m.capacity || e.BookedPackages != m.booked || e.RemainingPackages != m.capacity-m.booked {
		t.Fatalf("capacity event = %+v, model %+v", evs[0], m)
	}
}

// check runs after every action: the aggregate matches the model, booked stays within 0..capacity
// (ErrDepartureFull invariant), the version counts the successful changes, and the persisted form
// restores to an identical departure.
func (m *depModel) check(t *rapid.T) {
	d := m.d
	if d.Capacity() != m.capacity || d.Booked() != m.booked || d.State() != m.state || d.Version() != m.version {
		t.Fatalf("aggregate cap=%d booked=%d state=%s v=%d, model cap=%d booked=%d state=%s v=%d",
			d.Capacity(), d.Booked(), d.State(), d.Version(), m.capacity, m.booked, m.state, m.version)
	}
	if d.Booked() < 0 || d.Booked() > d.Capacity() || d.Remaining() != d.Capacity()-d.Booked() {
		t.Fatalf("booked %d outside 0..%d", d.Booked(), d.Capacity())
	}
	snap := d.Snapshot()
	back, err := Restore(snap)
	if err != nil {
		t.Fatalf("a reachable departure does not restore: %v (snapshot %+v)", err, snap)
	}
	if back.Snapshot() != snap {
		t.Fatalf("snapshot round trip changed the departure: %+v -> %+v", snap, back.Snapshot())
	}
}

// TestDepartureModelProp drives a Departure through random commands (book around the cutoff,
// release, change capacity, close, depart, arrive, cancel with valid and invalid reasons) against
// the documented state machine and counters.
func TestDepartureModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		capacity := rapid.IntRange(0, 6).Draw(t, "initialCapacity")
		s := baseSpec()
		s.CapacityPackages = capacity
		d, _, err := Schedule(s, true, t0)
		if err != nil {
			t.Fatalf("Schedule: %v", err)
		}
		m := &depModel{d: d, capacity: capacity, state: StateScheduled, version: 1, cutoff: s.CutoffAt}
		t.Repeat(map[string]func(*rapid.T){
			"book": m.book, "release": m.release, "capacity": m.changeCapacity, "close": m.closeIt,
			"depart": m.depart, "arrive": m.arrive, "cancel": m.cancel, "": m.check,
		})
	})
}

// TestSchedulePropTimesAndCapacity: Schedule accepts exactly cutoff <= departs < arrives with a
// capacity in 0..MaxInt32 on an open lane, and an accepted departure starts SCHEDULED at version 1
// with nothing booked.
func TestSchedulePropTimesAndCapacity(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		off := func(name string) int { return rapid.IntRange(-3, 3).Draw(t, name) }
		c, dp, a := off("cutoffMin"), off("departsMin"), off("arrivesMin")
		capacity := rapid.OneOf(rapid.IntRange(-2, 5), rapid.SampledFrom([]int{shared.MaxInt32, shared.MaxInt32 + 1})).Draw(t, "capacity")
		laneOpen := rapid.Bool().Draw(t, "laneOpen")
		s := baseSpec()
		s.CutoffAt, s.DepartsAt, s.ArrivesAt = t0.Add(time.Duration(c)*time.Minute), t0.Add(time.Duration(dp)*time.Minute), t0.Add(time.Duration(a)*time.Minute)
		s.CapacityPackages = capacity
		d, evs, err := Schedule(s, laneOpen, t0)
		switch {
		case capacity < 0 || capacity > shared.MaxInt32:
			propWant(t, "capacity", err, shared.ErrValidation)
		case c > dp || dp >= a:
			propWant(t, "times", err, ErrInvalidDepartureTimes)
		case !laneOpen:
			propWant(t, "lane", err, ErrLaneClosed)
		default:
			if err != nil {
				t.Fatalf("a valid spec was refused: %v", err)
			}
			if d.State() != StateScheduled || d.Version() != 1 || d.Booked() != 0 || d.Capacity() != capacity || len(evs) != 1 {
				t.Fatalf("new departure state=%s v=%d booked=%d cap=%d events=%d", d.State(), d.Version(), d.Booked(), d.Capacity(), len(evs))
			}
			return
		}
		if d != nil || evs != nil {
			t.Fatal("a refused Schedule returned a departure or events")
		}
	})
}

// TestRestorePropRejectsBrokenCounters: a snapshot whose booked count is negative or above the
// capacity never restores.
func TestRestorePropRejectsBrokenCounters(t *testing.T) {
	d, _, err := Schedule(baseSpec(), true, t0)
	if err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	rapid.Check(t, func(t *rapid.T) {
		snap := d.Snapshot()
		snap.CapacityPackages = rapid.IntRange(0, 5).Draw(t, "capacity")
		snap.BookedPackages = rapid.IntRange(-3, 9).Draw(t, "booked")
		_, err := Restore(snap)
		inRange := snap.BookedPackages >= 0 && snap.BookedPackages <= snap.CapacityPackages
		if inRange && err != nil {
			t.Fatalf("a consistent snapshot was refused: %v", err)
		}
		if !inRange && !errors.Is(err, shared.ErrInvalidSnapshot) {
			t.Fatalf("booked %d of %d restored: err = %v", snap.BookedPackages, snap.CapacityPackages, err)
		}
	})
}
