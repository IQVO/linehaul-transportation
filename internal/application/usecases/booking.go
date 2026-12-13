package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/repository"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
	"github.com/claudioed/linehaul-transportation/internal/domain/volume"
)

// bookingSet is the working set of one transaction that books, rebooks and
// cancels. It loads each departure once and saves after every change, so a
// departure keeps one version line inside the transaction and the repository
// always answers with the current state (ADR 0002 A14, A15).
type bookingSet struct {
	s      *Service
	ctx    context.Context
	now    time.Time
	deps   map[departure.ID]*departure.Departure
	events []shared.Event
}

func (s *Service) newBookingSet(ctx context.Context) *bookingSet {
	return &bookingSet{s: s, ctx: ctx, now: s.Clock.Now(), deps: map[departure.ID]*departure.Departure{}}
}

func (b *bookingSet) dep(id departure.ID) (*departure.Departure, error) {
	if d, ok := b.deps[id]; ok {
		return d, nil
	}
	d, err := b.s.Departures.Get(b.ctx, id)
	if err != nil {
		return nil, err
	}
	b.deps[id] = d
	return d, nil
}

func (b *bookingSet) save(d *departure.Departure) error {
	b.deps[d.ID()] = d
	return b.s.Departures.Save(b.ctx, d)
}

// next returns the next departure to take a booking: same origin, PICKUP,
// SCHEDULED, cutoff after now and after floor (the cutoff of the departure
// the booking leaves, skip), with room. inclusive also takes a pickup with
// the same cutoff as floor, such as the twin pickup on another lane: right
// for a booking that leaves a CANCELLED or FULL departure, never skip itself
// (ADR 0002 A14, A15; ADR 0018). A CLOSED departure needs a later cutoff.
func (b *bookingSet) next(origin string, floor time.Time, inclusive bool, skip departure.ID) (*departure.Departure, error) {
	f := repository.DepartureFilter{
		Origin: origin, Kind: departure.KindPickup, State: departure.StateScheduled, CutoffAfter: b.now, HasRoom: true, Limit: 2,
	}
	if floor.After(b.now) {
		if inclusive {
			f.CutoffFrom = floor
		} else {
			f.CutoffAfter = floor
		}
	}
	list, err := b.s.Departures.List(b.ctx, f)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		if d.ID() != skip {
			return b.dep(d.ID())
		}
	}
	return nil, nil
}

// sameCutoffAllowed reports whether a booking that left a departure for this
// reason may take a pickup with the same cutoff.
func sameCutoffAllowed(r volume.Reason) bool {
	return r == volume.ReasonDepartureCancelled || r == volume.ReasonDepartureFull
}

// bookOn books one package on d and saves it.
func (b *bookingSet) bookOn(d *departure.Departure) error {
	evs, err := d.Book(b.now)
	if err != nil {
		return err
	}
	b.events = append(b.events, evs...)
	return b.save(d)
}

func reasonOf(d *departure.Departure, err error) volume.Reason {
	switch {
	case d.State() == departure.StateCancelled:
		return volume.ReasonDepartureCancelled
	case errors.Is(err, departure.ErrDepartureFull):
		return volume.ReasonDepartureFull
	}
	return volume.ReasonDepartureClosed
}

// place books the locked assignment on its pickup departure, or rebooks it
// onto the next departure from the same origin, or records the failure.
func (b *bookingSet) place(vol *volume.ExpectedVolume, target departure.ID, origin string) error {
	d, err := b.dep(target)
	if isNotFound(err) {
		return b.rebookOrFail(vol, target, origin, volume.ReasonDepartureUnknown, time.Time{})
	}
	if err != nil {
		return err
	}
	berr := b.bookOn(d)
	if berr == nil {
		return vol.Book(d.ID())
	}
	if !errors.Is(berr, departure.ErrDepartureFull) && !errors.Is(berr, departure.ErrDepartureClosed) {
		return berr
	}
	return b.rebookOrFail(vol, target, d.OriginNodeID(), reasonOf(d, berr), d.CutoffAt())
}

// rebookOrFail moves the booking of vol, which cannot stay on from, to the next
// departure from origin (BookingMoved) or records BookingFailed.
func (b *bookingSet) rebookOrFail(vol *volume.ExpectedVolume, from departure.ID, origin string, reason volume.Reason, after time.Time) error {
	next, err := b.next(origin, after, sameCutoffAllowed(reason), from)
	if err != nil {
		return err
	}
	if next == nil {
		evs, ferr := vol.Fail(from, reason, b.now)
		b.events = append(b.events, evs...)
		return ferr
	}
	if err := b.bookOn(next); err != nil {
		return err
	}
	evs, err := vol.Rebook(from, next.ID(), b.now)
	b.events = append(b.events, evs...)
	return err
}

// maxRetriesPerPass bounds the FAILED rows one trigger of policy
// RetryFailedBooking looks at; the rest wait for the next trigger (ADR 0017).
const maxRetriesPerPass = 100

// retryFailed is policy RetryFailedBooking (ADR 0017) for one origin node, run
// by a trigger inside its own unit of work: it re-seats the FAILED rows of the
// node, oldest failure first, each on the next pickup after the departure it
// failed on (BookingMoved from the failed departure). It stops at the first
// row that finds no room and never calls Fail again, so BookingFailed is not
// repeated on every pass; the row stays FAILED for the next trigger.
func (b *bookingSet) retryFailed(nodeID string) error {
	vols, err := b.s.Volumes.ListFailedByNode(b.ctx, nodeID, maxRetriesPerPass)
	if err != nil {
		return err
	}
	for _, vol := range vols {
		seated, err := b.reseat(vol, nodeID)
		if err != nil || !seated {
			return err
		}
	}
	return nil
}

// reseat moves the booking of one FAILED row to the next pickup of the origin
// and reports whether it found a seat.
func (b *bookingSet) reseat(vol *volume.ExpectedVolume, origin string) (bool, error) {
	failedOn := vol.FailedOn()
	var after time.Time
	if fd, err := b.dep(failedOn); err == nil {
		after = fd.CutoffAt()
	} else if !isNotFound(err) {
		return false, err
	}
	next, err := b.next(origin, after, sameCutoffAllowed(vol.FailedReason()), failedOn)
	if err != nil || next == nil {
		return false, err
	}
	if err := b.bookOn(next); err != nil {
		if errors.Is(err, departure.ErrDepartureFull) || errors.Is(err, departure.ErrDepartureClosed) {
			return false, nil
		}
		return false, err
	}
	evs, err := vol.Rebook(failedOn, next.ID(), b.now)
	if err != nil {
		return false, err
	}
	b.events = append(b.events, evs...)
	return true, b.s.Volumes.Save(b.ctx, vol)
}

// cancel cancels the departures, then rebooks every assignment booked on them
// (ADR 0002 A15). strict makes a departure that is not SCHEDULED an error;
// otherwise it is skipped.
func (b *bookingSet) cancel(ids []departure.ID, reason string, strict bool) error {
	cancelled, err := b.cancelOnly(ids, reason, strict)
	if err != nil {
		return err
	}
	return b.rebookOff(cancelled)
}

// cancelOnly cancels the departures and returns the ones it cancelled; their
// bookings stay until rebookOff moves them.
func (b *bookingSet) cancelOnly(ids []departure.ID, reason string, strict bool) ([]*departure.Departure, error) {
	var cancelled []*departure.Departure
	for _, id := range ids {
		d, err := b.dep(id)
		if err != nil {
			return nil, err
		}
		evs, err := d.Cancel(reason, b.now)
		if errors.Is(err, shared.ErrIllegalTransition) && !strict {
			continue
		}
		if err != nil {
			return nil, err
		}
		b.events = append(b.events, evs...)
		if err := b.save(d); err != nil {
			return nil, err
		}
		cancelled = append(cancelled, d)
	}
	return cancelled, nil
}

// rebookOff moves every booking off the cancelled departures (ADR 0002 A15).
func (b *bookingSet) rebookOff(cancelled []*departure.Departure) error {
	for _, d := range cancelled {
		if err := b.moveBookingsOff(d); err != nil {
			return err
		}
	}
	return nil
}

func (b *bookingSet) moveBookingsOff(d *departure.Departure) error {
	vols, err := b.s.Volumes.ListBookedOn(b.ctx, d.ID())
	if err != nil {
		return err
	}
	for _, vol := range vols {
		// Release fails only when the departure holds nothing: the row and the
		// departure disagree, and the booking is moved off anyway.
		if _, rerr := d.Release(b.now); rerr == nil {
			if err := b.save(d); err != nil {
				return err
			}
		}
		if err := b.rebookOrFail(vol, d.ID(), d.OriginNodeID(), volume.ReasonDepartureCancelled, d.CutoffAt()); err != nil {
			return err
		}
		if err := b.s.Volumes.Save(b.ctx, vol); err != nil {
			return err
		}
	}
	return nil
}
