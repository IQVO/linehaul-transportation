package usecases

import (
	"context"
	"time"

	"github.com/claudioed/linehaul-transportation/internal/application/repository"
	"github.com/claudioed/linehaul-transportation/internal/application/views"
	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// ListDeparturesQuery is the input of ListDepartures; a nil From or To does not filter.
type ListDeparturesQuery struct {
	Origin      string
	Destination string
	From        *time.Time
	To          *time.Time
	// Limit 0 means repository.DefaultListLimit (ListDepartures) or
	// repository.DefaultPageLimit (ListDeparturesPage).
	Limit int
	// After is the keyset position of ListDeparturesPage; nil is the first page.
	After *repository.DepartureCursor
}

// isZeroBound reports an explicit upper bound of 0001-01-01T00:00:00Z. The
// filter reads a zero instant as "no bound", yet no cutoff is before it.
func isZeroBound(to *time.Time) bool { return to != nil && to.IsZero() }

// ListDepartures lists departures by origin, destination and cutoff window
// (ADR 0002 A24).
func (s *Service) ListDepartures(ctx context.Context, q ListDeparturesQuery) (views.DepartureList, error) {
	if q.Limit < 0 || q.Limit > repository.MaxListLimit {
		return views.DepartureList{}, shared.Invalid("limit must be between 1 and %d", repository.MaxListLimit)
	}
	f := repository.DepartureFilter{Origin: q.Origin, Destination: q.Destination, Limit: q.Limit}
	if q.From != nil {
		f.CutoffFrom = *q.From
	}
	if q.To != nil {
		f.CutoffTo = *q.To
	}
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return views.DepartureList{}, shared.Invalid("from is after to")
	}
	if isZeroBound(q.To) {
		return views.FromDepartures(nil), nil
	}
	list, err := s.Departures.List(ctx, f)
	if err != nil {
		return views.DepartureList{}, err
	}
	return views.FromDepartures(list), nil
}

// ListDeparturesPage is the keyset-paged list behind GET /departures: at most
// Limit departures (1..repository.MaxPageLimit, default DefaultPageLimit)
// ordered by (cutoffAt, departureId) after q.After, plus the cursor of the next
// page, nil on the last one.
func (s *Service) ListDeparturesPage(ctx context.Context, q ListDeparturesQuery) (views.DepartureList, *repository.DepartureCursor, error) {
	limit := q.Limit
	if limit == 0 {
		limit = repository.DefaultPageLimit
	}
	if limit < 1 || limit > repository.MaxPageLimit {
		return views.DepartureList{}, nil, shared.Invalid("limit must be between 1 and %d", repository.MaxPageLimit)
	}
	if q.From != nil && q.To != nil && q.From.After(*q.To) {
		return views.DepartureList{}, nil, shared.Invalid("from is after to")
	}
	f := repository.DepartureFilter{Origin: q.Origin, Destination: q.Destination, After: q.After, Limit: limit + 1}
	if q.From != nil {
		f.CutoffFrom = *q.From
	}
	if q.To != nil {
		f.CutoffTo = *q.To
	}
	if isZeroBound(q.To) {
		return views.FromDepartures(nil), nil, nil
	}
	list, err := s.Departures.List(ctx, f)
	if err != nil {
		return views.DepartureList{}, nil, err
	}
	var next *repository.DepartureCursor
	if len(list) > limit {
		list = list[:limit]
		last := list[limit-1]
		next = &repository.DepartureCursor{CutoffAt: last.CutoffAt(), ID: string(last.ID())}
	}
	return views.FromDepartures(list), next, nil
}

// GetDeparture returns one departure.
func (s *Service) GetDeparture(ctx context.Context, id string) (views.Departure, error) {
	d, err := s.Departures.Get(ctx, departure.ID(id))
	if err != nil {
		return views.Departure{}, err
	}
	return views.FromDeparture(d), nil
}

// CancelDeparture cancels a SCHEDULED departure with a reason, rebooks the
// assignments booked on it (BookingMoved or BookingFailed) and returns it. A
// CANCELLED departure is returned unchanged.
func (s *Service) CancelDeparture(ctx context.Context, id, reason string) (views.Departure, error) {
	var out views.Departure
	err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) {
		b := s.newBookingSet(ctx)
		d, err := b.dep(departure.ID(id))
		if err != nil {
			return nil, err
		}
		if d.State() != departure.StateCancelled {
			if err := b.cancel([]departure.ID{d.ID()}, reason, true); err != nil {
				return nil, err
			}
		}
		out = views.FromDeparture(d)
		return b.events, nil
	})
	return out, err
}

// ChangeDepartureCapacity sets the package capacity of a SCHEDULED departure
// (gap G28, ADR 0002 A23). A pickup that gains room runs policy
// RetryFailedBooking for its origin node (ADR 0017).
func (s *Service) ChangeDepartureCapacity(ctx context.Context, id string, capacity int) (views.Departure, error) {
	var out views.Departure
	err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) {
		b := s.newBookingSet(ctx)
		d, err := b.dep(departure.ID(id))
		if err != nil {
			return nil, err
		}
		before := d.Remaining()
		evs, err := d.ChangeCapacity(capacity, b.now)
		if err != nil {
			return nil, err
		}
		if len(evs) > 0 {
			if err := b.save(d); err != nil {
				return nil, err
			}
		}
		// A pickup that gains room may seat an assignment that failed (ADR 0017).
		if d.Kind() == departure.KindPickup && d.Remaining() > before {
			if err := b.retryFailed(d.OriginNodeID()); err != nil {
				return nil, err
			}
		}
		out = views.FromDeparture(d)
		return append(evs, b.events...), nil
	})
	return out, err
}
