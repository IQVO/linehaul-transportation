package usecases

import (
	"context"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// maxLaneCancelsPerPass bounds the departures one pass of policy
// CancelOnLaneClosed cancels; past the cap it logs at ERROR and the next
// HorizonRoll cancels the rest (ADR 0018).
const maxLaneCancelsPerPass = 500

// closeLane is policy CancelOnLaneClosed (ADR 0018) for one CLOSED lane,
// inside the caller's unit of work, in three steps:
//  1. cancel every SCHEDULED departure of the lane that has not left yet
//     (reason LANE_CLOSED), keeping their bookings for step 3;
//  2. re-plan the pickups of the lane's origin (policy PickupFromCutoffs), so
//     a node with another open outbound lane gets its pickups on it now;
//  3. rebook the displaced bookings, each on the next pickup of the origin
//     from the cancelled departure's cutoff inclusive (BookingMoved), or
//     BookingFailed when nothing has room.
//
// Cancelling first keeps the re-plan from cancelling the closed lane's
// pickups as PROFILE_REVISED; rebooking last lets a booking take the
// same-cutoff pickup on the new lane with one BookingMoved. A lane with
// nothing left to cancel is a no-op.
func (s *Service) closeLane(ctx context.Context, lane network.LaneView) ([]shared.Event, error) {
	b := s.newBookingSet(ctx)
	cancelled, err := s.cancelDeparturesOfLane(ctx, b, lane.ID)
	if err != nil || len(cancelled) == 0 {
		return nil, err
	}
	evs := b.events
	b.events = nil
	planned, err := s.ensurePickups(ctx, lane.Origin)
	if err != nil {
		return nil, err
	}
	if err := b.rebookOff(cancelled); err != nil {
		return nil, err
	}
	return append(append(evs, planned...), b.events...), nil
}

// cancelDeparturesOfLane cancels, without rebooking, at most
// maxLaneCancelsPerPass SCHEDULED departures of the lane whose departsAt is
// after now, and returns them.
func (s *Service) cancelDeparturesOfLane(ctx context.Context, b *bookingSet, laneID string) ([]*departure.Departure, error) {
	future, err := s.Departures.ListScheduledByLane(ctx, laneID, b.now, maxLaneCancelsPerPass+1)
	if err != nil {
		return nil, err
	}
	if len(future) > maxLaneCancelsPerPass {
		s.Logger.ErrorContext(ctx, "closed lane has more future departures than one pass cancels; the next horizon roll cancels the rest",
			"lane", sanitizeLog(laneID), "cap", maxLaneCancelsPerPass)
		future = future[:maxLaneCancelsPerPass]
	}
	ids := make([]departure.ID, 0, len(future))
	for _, d := range future {
		ids = append(ids, d.ID())
	}
	return b.cancelOnly(ids, ReasonLaneClosed, false)
}

// sweepClosedLanes runs policy CancelOnLaneClosed for every CLOSED lane, each
// in its own unit of work, so the departures a capped pass left are cancelled
// on the next HorizonRoll (ADR 0018). A failing lane is counted and logged.
func (s *Service) sweepClosedLanes(ctx context.Context, rep *GenerateReport) error {
	lanes, err := s.Lanes.ListClosed(ctx)
	if err != nil {
		return err
	}
	for _, lane := range lanes {
		err := s.write(ctx, func(ctx context.Context) ([]shared.Event, error) { return s.closeLane(ctx, lane) })
		rep.add(0, err)
		s.logFailure(ctx, "closed lane", lane.ID, err)
	}
	return nil
}
