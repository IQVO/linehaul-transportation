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

func propWant(t *rapid.T, name string, err, want error) {
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", name, err, want)
	}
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
