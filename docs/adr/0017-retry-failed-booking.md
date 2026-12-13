# ADR 0017: a failed booking is retried when room appears (policy RetryFailedBooking)

## Status

Accepted (2026-12-13). Amends [ADR 0002](./0002-aggregates-and-invariants.md) A14 (rebooking): A14 left an assignment FAILED for good.
ADR 0013 does not exist in the index; its number is not reused.

## Context

A lock that finds no seat (`HandleLocked`, policy `BookOnLock`) or a cancellation that finds no room for a booking ends in
`ExpectedVolume.Fail`: the row is FAILED, `bookedOn` is cleared and `BookingFailed` goes to the outbox. Nothing read a FAILED row again.
A pickup generated later (the horizon rolls) or a capacity raise could give the group a seat, but the group stayed without one.
delivery-promise already reacts to `BookingFailed` (it flags the promise AT_RISK and re-promises), and order-sourcing only records it, so
the open part was the booking itself.

## Decision

- **Policy `RetryFailedBooking`** re-seats FAILED rows. It runs inside the unit of work of two existing triggers, per origin node:
  1. the tail of `ensurePickups` (`HorizonRoll`, a declared profile, an activated node: every place that schedules pickups);
  2. `ChangeDepartureCapacity` of a PICKUP that gained room (`remaining` grew).
- **One pass:** list the node's FAILED rows oldest failure first (`failedAt`, then assignment id; at most 100 per pass), and for each find
  the next pickup of the same origin with the rules of A14 (SCHEDULED, cutoff later than the failed departure's and than now, room).
  The row books it and `Rebook` raises **`BookingMoved{assignmentId, fromDepartureId = the departure it failed on, toDepartureId}`**.
  The pass **stops at the first row that finds no room** and never calls `Fail` again: the row stays FAILED, no second
  `BookingFailed` is raised, and the next trigger tries again.
- **No new event and no contract change.** `BookingMoved` already means "the booking now sits on `to`"; order-sourcing and delivery-promise
  handle it as they do any move. The schema of `BookingMoved` is unchanged; its description says a failed booking can be re-seated.
- **The row remembers the failure.** `ExpectedVolume` stores `failedOn`, `failedReason` and `failedAt` while FAILED (cleared by
  `Book`, `Rebook` and `Cancel`). `Rebook` from FAILED was already legal. `VolumeRepository.ListFailedByNode(nodeId, limit)` is the new port
  method (Postgres, memory, repository contract).
- **Migration `0003_expected_volume_failed`** adds the three nullable columns and the partial index `(node_id, failed_at NULLS FIRST,
  assignment_id) WHERE state = 'FAILED'`. Rows already FAILED are backfilled with `failed_on = departure_id`; their reason and time are
  unknown (NULL) and they are retried first.
- **Idempotency.** A row goes FAILED to BOOKED once. The version compare-and-swap on the row and on the departure makes a racing second
  pass roll back with `ErrConcurrentUpdate`; its trigger runs again later and finds the row BOOKED. The outbox mints the event id once.

## Consequences

- A FAILED group gets its seat as soon as capacity exists, with a `BookingMoved` the consumers already understand.
- delivery-promise picks its own path on `BookingMoved` and may revise the promise to a different departure than the one linehaul chose:
  one extra bounded revise cycle. A re-seat that follows a `PromiseUnkeepable` is late but harmless.
- A backfilled row whose booking moved before it failed has `failed_on` = the planned departure, not the last one. order-sourcing
  ignores a `BookingMoved` whose `from` does not match its current pickup silently, so that re-seat is recorded in linehaul only.
  This is accepted.
- Raising capacity of the failed departure itself does not re-seat: the search never takes the departure the row failed on. Since
  ADR 0018 a FULL or CANCELLED failure may take a pickup with the same cutoff on another lane.
- The `system/<version>` asset bundle is not rebuilt by this change.
