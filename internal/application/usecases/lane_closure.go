package usecases

import (
	"context"
	"errors"

	"github.com/claudioed/linehaul-transportation/internal/application/ports"

	"github.com/claudioed/linehaul-transportation/internal/domain/departure"
	"github.com/claudioed/linehaul-transportation/internal/domain/network"
	"github.com/claudioed/linehaul-transportation/internal/domain/shared"
)

// maxLaneCancelsPerPass bounds the departures one pass of policy
// CancelOnLaneClosed cancels; past the cap it logs at ERROR and the next
// HorizonRoll cancels the rest (ADR 0018).
const maxLaneCancelsPerPass = 500

// closeLane is policy CancelOnLaneClosed (ADR 0018) for one CLOSED lane,
// inside the caller's unit of work, in four steps:
//  1. cancel every SCHEDULED departure of the lane that has not left yet
//     (reason LANE_CLOSED), keeping their bookings for step 3;
//  2. re-plan the pickups of the lane's origin (policy PickupFromCutoffs), so
//     a node with another open outbound lane gets its pickups on it now;
//  3. rebook the displaced bookings, each on the next pickup of the origin
//     from the cancelled departure's cutoff inclusive (BookingMoved), or
//     BookingFailed when nothing has room;
//  4. run policy RetryFailedBooking for the origin (ADR 0017), so older
//     FAILED rows take what room is left after the displaced bookings.
//
// Cancelling first keeps the re-plan from cancelling the closed lane's
// pickups as PROFILE_REVISED; rebooking before the retry lets the bookings
// that just lost their seat keep the same cutoff on the new lane. A lane with
// nothing left to cancel is a no-op.
func (s *Service) closeLane(ctx context.Context, lane network.LaneView) ([]shared.Event, error) {
	b := s.newBookingSet(ctx)
	cancelled, err := s.cancelDeparturesOfLane(ctx, b, lane.ID)
	if err != nil || len(cancelled) == 0 {
		return nil, err
	}
	if _, err := s.planPickups(ctx, b, lane.Origin); err != nil {
		return nil, err
	}
	if err := b.rebookOff(cancelled); err != nil {
		return nil, err
	}
	if err := b.retryFailed(lane.Origin); err != nil {
		return nil, err
	}
	return b.events, nil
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

// maxClosedLanesPerRoll bounds the CLOSED lanes one HorizonRoll sweeps; the
// rest wait for the next roll (ADR 0018).
const maxClosedLanesPerRoll = 100

// sweepClosedLanes runs policy CancelOnLaneClosed for the CLOSED lanes that
// still have SCHEDULED departures ahead (at most maxClosedLanesPerRoll), each
// in its own unit of work, so what a capped pass or an older closure left is
// cancelled on the next HorizonRoll (ADR 0018). A version conflict (another
// replica's roll got there first) is retried once; a lane that still fails is
// counted in Failed and logged, and the next roll finishes it.
func (s *Service) sweepClosedLanes(ctx context.Context, rep *GenerateReport) error {
	lanes, err := s.Lanes.ListClosedWithScheduled(ctx, s.Clock.Now(), maxClosedLanesPerRoll)
	if err != nil {
		return err
	}
	for _, lane := range lanes {
		sweep := func(ctx context.Context) ([]shared.Event, error) { return s.closeLane(ctx, lane) }
		err := s.write(ctx, sweep)
		if errors.Is(err, ports.ErrConcurrentUpdate) {
			err = s.write(ctx, sweep)
		}
		rep.add(0, err)
		s.logFailure(ctx, "closed lane", lane.ID, err)
	}
	return nil
}
