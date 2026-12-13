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
  cancels every departure of the lane that is SCHEDULED and whose `departsAt` is after now. It uses the CancelDeparture path
  (`bookingSet.cancel`), so each one raises `DepartureCancelled` with reason **`LANE_CLOSED`** and every assignment booked on it is
  rebooked on the next pickup of the same origin (`BookingMoved`) or fails (`BookingFailed`, reason `DEPARTURE_CANCELLED`), as in A15.
  All the lane's departures are cancelled before any booking moves, so a booking never moves onto another departure of the closed lane.
- **Untouched:** departures already CLOSED, DEPARTED, ARRIVED or CANCELLED, and SCHEDULED ones whose `departsAt` has passed (the trip is
  under way or about to be; dispatch or a planner settles it).
- **Bounded pass.** One event cancels at most 500 departures (`maxLaneCancelsPerPass`); past the cap it logs at ERROR and the rest stay
  SCHEDULED for a planner. A 14-day horizon holds far fewer departures per lane.
- **Idempotency.** A redelivered `LaneClosed` is dropped by the inbox. A second `LaneClosed` (new id) for a lane already CLOSED still runs
  the pass; it finds nothing SCHEDULED ahead and raises nothing, and it would cancel leftovers planned before this decision.
- **New port method** `DepartureRepository.ListScheduledByLane(laneId, departsAfter, limit)`, ordered by `departsAt` then id (Postgres,
  memory, repository contract). No migration: lane closures are rare and the query reads at most 501 rows.
- **No new event, no schema change.** `DepartureCancelled.reason` is a free string in `apis/asyncapi.yaml`; its consumers
  (order-sourcing, delivery-promise) decode only `departureId`. `BookingMoved` and `BookingFailed` are unchanged.

## Consequences

- Bookings leave a closed lane as soon as it closes; order-sourcing records each move as it does for any cancelled pickup, and
  delivery-promise flags the promise at risk.
- A node whose only outbound lane closes gets no new pickups (no default outbound lane, A8); its bookings fail and wait for policy
  RetryFailedBooking (ADR 0017) once a lane opens again.
- Pickups of a node with a second open lane are not re-planned onto it by the close itself; the next `HorizonRoll` does.
- The `system/<version>` asset bundle is not rebuilt by this change.
