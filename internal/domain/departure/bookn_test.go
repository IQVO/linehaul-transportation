package departure

import (
	"errors"
	"testing"

	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

func TestBookNBooksAllOrNone(t *testing.T) {
	d := mustSchedule(t, func(s *Spec) { s.CapacityPackages = 5 })
	for _, n := range []int{0, -1} {
		if _, err := d.BookN(n, t0); !errors.Is(err, shared.ErrValidation) {
			t.Fatalf("BookN(%d): %v", n, err)
		}
	}
	if _, err := d.BookN(6, t0); !errors.Is(err, ErrDepartureFull) || d.Booked() != 0 || d.Version() != 1 {
		t.Fatalf("over: %v, booked %d", err, d.Booked())
	}
	evs, err := d.BookN(3, t0)
	if err != nil || d.Booked() != 3 || d.Version() != 2 || len(evs) != 1 {
		t.Fatalf("three: %v %v booked %d version %d", evs, err, d.Booked(), d.Version())
	}
	if ev := evs[0].(DepartureCapacityChanged); ev.BookedPackages != 3 || ev.RemainingPackages != 2 {
		t.Fatalf("event = %+v", ev)
	}
	if _, err := d.BookN(2, cutoff); err != nil || d.Booked() != 5 {
		t.Fatalf("exactly full at the cutoff: %v, booked %d", err, d.Booked())
	}
}
