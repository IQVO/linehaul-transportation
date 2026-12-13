package usecases

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// maxLaneCancelsPerPass bounds the departures one LaneClosed cancels; a lane
// with more future departures is logged at ERROR and the rest stay SCHEDULED
// for a planner (ADR 0018).
const maxLaneCancelsPerPass = 500

// closeLane cancels the lane's future departures, then re-plans the pickups of
// its origin (policy PickupFromCutoffs): when the node has another open
// outbound lane the pickups are scheduled on it now, and policy
// RetryFailedBooking re-seats the bookings that the cancellation failed
// (ADR 0017, ADR 0018). Cancelling first keeps the pickups of the closed lane
// from being cancelled as PROFILE_REVISED by the re-plan.
func (s *Service) closeLane(ctx context.Context, lane network.LaneView) ([]shared.Event, error) {
	evs, err := s.cancelDeparturesOfLane(ctx, lane.ID)
	if err != nil {
		return nil, err
	}
	planned, err := s.ensurePickups(ctx, lane.Origin)
	return append(evs, planned...), err
}

// cancelDeparturesOfLane is policy CancelOnLaneClosed (ADR 0018): every
// SCHEDULED departure of the closed lane that has not left yet is cancelled
// with reason LANE_CLOSED through the CancelDeparture path, which rebooks the
// assignments booked on it (BookingMoved or BookingFailed, ADR 0002 A15). It
// runs inside the caller's unit of work; a lane with nothing left is a no-op.
func (s *Service) cancelDeparturesOfLane(ctx context.Context, laneID string) ([]shared.Event, error) {
	b := s.newBookingSet(ctx)
	future, err := s.Departures.ListScheduledByLane(ctx, laneID, b.now, maxLaneCancelsPerPass+1)
	if err != nil {
		return nil, err
	}
	if len(future) > maxLaneCancelsPerPass {
		s.Logger.ErrorContext(ctx, "closed lane has more future departures than one pass cancels; the rest stay scheduled",
			"lane", sanitizeLog(laneID), "cap", maxLaneCancelsPerPass)
		future = future[:maxLaneCancelsPerPass]
	}
	ids := make([]departure.ID, 0, len(future))
	for _, d := range future {
		ids = append(ids, d.ID())
	}
	err = b.cancel(ids, ReasonLaneClosed, false)
	return b.events, err
}
