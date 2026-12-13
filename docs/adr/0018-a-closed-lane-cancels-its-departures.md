# ADR 0018: a closed lane cancels its future scheduled departures

## Status

Accepted (2026-12-13). Amends [ADR 0002](./0002-aggregates-and-invariants.md) A12 (LaneClosed) and A27 (cancel reasons).

## Context

`LaneClosed` from node-topology only flipped the LaneView row to CLOSED. `ErrLaneClosed` stopped new scheduling, so policy
`HorizonRoll` added nothing on the lane, but the departures already planned on it stayed SCHEDULED: pickups kept taking bookings
from order-sourcing, and line-haul departures kept their packages, on a lane that no longer runs. A planner had to cancel each one by
hand through `POST /departures/{id}/cancellations`.

## Decision

- **Policy `CancelOnLaneClosed`.** `HandleLaneClosed` marks the lane CLOSED and, in the same unit of work (and the same inbox claim),
  runs four steps:
  1. cancel every departure of the lane that is SCHEDULED and whose `departsAt` is after now, each raising `DepartureCancelled` with
     reason **`LANE_CLOSED`**; the bookings stay on them for step 3;
  2. re-plan the pickups of the lane's origin (policy `PickupFromCutoffs` without its retry tail): when the node has another open outbound
     lane, its pickups are scheduled on it now (`DepartureScheduled`; pickup ids carry the lane id, so they do not collide with the
     cancelled ones);
  3. rebook every displaced booking on the next pickup of the same origin from the cancelled departure's cutoff **inclusive** (and after
     now), so it takes the same-cutoff replacement pickup of step 2: one `BookingMoved` (plus `DepartureCapacityChanged`), or one
     `BookingFailed` (reason `DEPARTURE_CANCELLED`) when nothing has room. Never both for one close;
  4. run policy RetryFailedBooking (ADR 0017) for the origin, so older FAILED rows take only the room left after step 3. The
     bookings that just lost their seat go first: they were seated, an older failure was not.

  Cancelling first keeps step 2 from cancelling the closed lane's unbooked pickups as `PROFILE_REVISED`; all the lane's departures are
  cancelled before any booking moves, so a booking never lands on another departure of the closed lane. A lane with nothing left to
  cancel is a no-op (no re-plan, no event).
- **Same-cutoff rebook (amends ADR 0002 A14, A15).** A booking that leaves a CANCELLED departure searches from that departure's cutoff
  inclusive, whatever cancelled it (planner, node suspension, profile revision, lane closure). A booking refused by a FULL departure
  does the same, never taking the full departure itself: a pickup with the same cutoff on another lane that has room is as good a seat.
  Policy RetryFailedBooking (ADR 0017) applies the same rule to a row that FAILED with `DEPARTURE_CANCELLED` or `DEPARTURE_FULL`, so
  raising the capacity of the failed departure itself still does not re-seat on it. A booking refused by a CLOSED departure (its load
  closed) keeps the strictly later cutoff: the same-cutoff trip is being loaded. Every search also keeps `cutoffAt > now`, so a pickup
  past its own cutoff is never a target.
- **Untouched:** departures already CLOSED, DEPARTED, ARRIVED or CANCELLED, and SCHEDULED ones whose `departsAt` has passed (the trip is
  under way or about to be; dispatch or a planner settles it).
- **The filter is `departsAt > now`, not the cutoff.** NodeSuspended and NodeRetired cancel the pickups whose `cutoffAt` is after now
  (`cancelPickupsOf`, A10): a pickup past its cutoff has stopped taking bookings and its packages are being handed over at a node that
  still exists, so the trip runs. A closed lane is different: no trip runs on it any more, so a departure past its cutoff but not yet
  left would only strand its bookings and its load. Cancelling it moves those bookings now. A departure whose `departsAt` has passed
  is already under way and is left to dispatch or a planner.
- **Bounded pass, self-healing.** One pass cancels at most 500 departures (`maxLaneCancelsPerPass`); past the cap it logs at ERROR.
  Policy `HorizonRoll` (`GenerateDepartures`) runs the same pass for at most 100 CLOSED lanes that still have a SCHEDULED departure
  leaving after now (`LaneViewRepository.ListClosedWithScheduled(departsAfter, limit)`, an `EXISTS` probe served by
  `idx_departures_lane_state_departs`), one unit of work per lane, so the rest is cancelled on the next roll and a lane with nothing left
  costs nothing. A 14-day horizon holds far fewer departures per lane. The first roll after this release is a one-time burst that cancels
  the departures of lanes closed before this decision. A version conflict with another replica sweeping the same lane is retried once;
  a lane that still conflicts is counted in `failed` and logged, and the next roll finishes it.
- **Idempotency.** A redelivered `LaneClosed` is dropped by the inbox. A second `LaneClosed` (new id) for a lane already CLOSED still runs
  the pass; it finds nothing SCHEDULED ahead and raises nothing, and it would cancel leftovers planned before this decision.
- **New port method** `DepartureRepository.ListScheduledByLane(laneId, departsAfter, limit)`, ordered by `departsAt` then id (Postgres,
  memory, repository contract). Migration `0004_departures_lane_index` adds the index
  `idx_departures_lane_state_departs (lane_id, state, departs_at)` that serves exactly this scan.
- **No new event, no schema change.** `DepartureCancelled.reason` is a free string in `apis/asyncapi.yaml`; its consumers
  (order-sourcing, delivery-promise) decode only `departureId`. `BookingMoved` and `BookingFailed` are unchanged.

## Consequences

- Bookings leave a closed lane as soon as it closes; order-sourcing records each move as it does for any cancelled pickup, and
  delivery-promise flags the promise at risk.
- A node whose only outbound lane closes gets no new pickups (no default outbound lane, A8); its bookings fail and wait for policy
  RetryFailedBooking (ADR 0017) once a lane opens again.
- A node with a second open lane gets its pickups on it in the same transaction as the close, and each booking moves to the pickup with
  the same cutoff on the new lane: one `BookingMoved` per booking, no `BookingFailed`.
- A planner cancel now moves a booking to another pickup of the origin with the same cutoff when one has room, instead of one cycle later.
- Events of one close: `DepartureCancelled` (LANE_CLOSED) per cancelled departure, `DepartureScheduled` per new pickup,
  `DepartureCapacityChanged` per booked or released seat on a SCHEDULED departure, `BookingMoved` or `BookingFailed` per booking.
- The `system/<version>` asset bundle is not rebuilt by this change.
