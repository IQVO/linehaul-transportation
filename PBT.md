# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each). CI: job `prop-fuzz` in `ci.yml`; nightly in `fuzz-nightly.yml`.

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzAnswerListDeparturesArguments` | `internal/adapters/inbound/a2a` | FuzzAnswerListDeparturesArguments: well-formed list_departures arguments of any text/limit give a 422 for a limit outside 0..1000 or an unparsable instant, else a list that respects the limit and the origin/destination filters. |
| `FuzzAnswerRawSkillRequest` | `internal/adapters/inbound/a2a` | FuzzAnswerRawSkillRequest: any text in the first message part gets an answer that is either a result or a problem, never both and never neither; a problem is a request-shape (400) or validation (422) or not-found (404) answer, never an internal error (500), and nothing panics. |
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent document decodes as the empty object). |
| `FuzzContainsNULAgreesWithJSONStrings` | `internal/adapters/inbound/http` | FuzzContainsNULAgreesWithJSONStrings: containsNUL never panics on any bytes, and for a JSON string it agrees with the string itself (raw NUL byte or the \u0000 escape found; an escaped backslash followed by "u0000" is not a NUL). |
| `FuzzDecodeBodyAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeBodyAcceptsOnlyOneJSONValue: any request body either decodes or is refused, and an accepted body is exactly one valid JSON value (a stray closing bracket or a second document is never accepted) or empty (documented: an empty body leaves dest at its zero value). |
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzConsumersHandleEventData` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleEventData: a valid CloudEvents 1.0 envelope of any consumed type around ANY data payload never panics, and the outcome is nil (applied or skipped) or a classified poison message (dead-lettered at once). Any other error would be a transient failure that retries a message that can never succeed. |
| `FuzzConsumersHandleRawMessage` | `internal/adapters/inbound/kafka` | FuzzConsumersHandleRawMessage: any bytes on a topic never panic a consumer and are never returned as an error (a non-CloudEvent is logged and skipped). |
| `FuzzGetDepartureID` | `internal/adapters/inbound/mcp` | FuzzGetDepartureID: any id answers with the seeded departure of that exact id or a not-found / validation error, never an internal error and never a different departure. |
| `FuzzListDeparturesArgs` | `internal/adapters/inbound/mcp` | FuzzListDeparturesArgs: any filter text and limit either fails with a validation error (a limit outside 0..1000, an unparsable instant, from after to; never an internal error) or returns exactly the seeded departures that match origin, destination and [from, to) on cutoffAt, ordered by cutoffAt then id, cut at the limit (default |
| `FuzzParseClock` | `internal/domain/network` | FuzzParseClock: ParseClock accepts exactly the strict "HH:mm" 24-hour form (checked against a regular expression, not against time.Parse), returns 0..1439 minutes, and formats back to the same text; it never panics. |
| `FuzzParseWeekday` | `internal/domain/network` | FuzzParseWeekday: any accepted name is a weekday name in any letter case, and its canonical name parses back to the same weekday; it never panics. |
| `FuzzProfileValidate` | `internal/domain/network` | FuzzProfileValidate: Validate never panics on any profile text, and a profile it accepts has every clock parsing, every day a known weekday and a positive cap. |
| `FuzzValidID` | `internal/domain/shared` | FuzzValidID: ValidID accepts exactly 1 to 64 characters of A-Z a-z 0-9 . _ : - starting with a letter or digit (checked against a regular expression), and never panics on arbitrary bytes. |
| `FuzzValidText` | `internal/domain/shared` | FuzzValidText: an accepted text is non-empty, trimmed, within the limit, and free of control characters; ValidText and ValidTextN(MaxText) agree. It never panics on arbitrary bytes. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestConsumersPropRedeliveryIsIdempotent` | `internal/adapters/inbound/kafka` | TestConsumersPropRedeliveryIsIdempotent: Kafka is at-least-once. Delivering every event twice in a row, and then the whole stream once more, leaves the store exactly as a single delivery does (same rows, same versions, same outbox) because the inbox ignores a seen event id. |
| `TestDepartureModelProp` | `internal/domain/departure` | TestDepartureModelProp drives a Departure through random commands (book around the cutoff, release, change capacity, close, depart, arrive, cancel with valid and invalid reasons) against the documented state machine and counters. |
| `TestRestorePropRejectsBrokenCounters` | `internal/domain/departure` | TestRestorePropRejectsBrokenCounters: a snapshot whose booked count is negative or above the capacity never restores. |
| `TestSchedulePropTimesAndCapacity` | `internal/domain/departure` | TestSchedulePropTimesAndCapacity: Schedule accepts exactly cutoff <= departs < arrives with a capacity in 0..MaxInt32 on an open lane, and an accepted departure starts SCHEDULED at version 1 with nothing booked. |
| `TestLoadModelProp` | `internal/domain/load` | TestLoadModelProp drives a Load through AddPackage / Close / Dispatch / Receive with random repository answers and departure states against the documented rules, including the capacity snapshot bound and the idempotent re-add. |
| `TestClockPropRoundTrip` | `internal/domain/network` | TestClockPropRoundTrip: every minute of the day formats and parses back, and the weekday names round trip in any case. |
| `TestDefaultOutboundLanePropIsTheBestCandidate` | `internal/domain/network` | TestDefaultOutboundLanePropIsTheBestCandidate: the chosen lane is an OPEN GROUND lane leaving the node, and no other such lane beats it on (destination rank, transit minutes, id); with no such lane nothing is chosen. |
| `TestDefinePropSlotRules` | `internal/domain/schedule` | TestDefinePropSlotRules: Define accepts a slot list exactly when every slot has cutoff <= departs and no two slots of the same weekday have intersecting windows; an accepted schedule restores from its snapshot. |
| `TestPlanLanePropEverySpecIsLegal` | `internal/domain/schedule` | TestPlanLanePropEverySpecIsLegal: every departure planned from a random weekly template is a legal departure in the future that belongs to a template slot, arrives after it departs (whatever the two zones), and a retired schedule or a vendor fulfillment-center origin plans none. |
| `TestPlanPickupsPropDSTZonesStayLegal` | `internal/domain/schedule` | TestPlanPickupsPropDSTZonesStayLegal: in zones that change their clocks (a spring-forward gap swallows some local cutoffs, a fall-back hour repeats others; Lord Howe moves by 30 minutes), every planned pickup is still a legal departure after now, arrives exactly the lane transit after it leaves, and no id repeats. The local-cloc |
| `TestPlanPickupsPropEverySpecIsLegal` | `internal/domain/schedule` | TestPlanPickupsPropEverySpecIsLegal: for any valid node profile, every planned pickup is a legal departure (departure.Schedule accepts it), leaves at its cutoff on an operating, non-holiday day the cutoff applies to, lies after now and inside the horizon, has a unique id and a capacity in 1..MaxInt32 that respects the cutoff's m |
| `TestExpectedVolumeModelProp` | `internal/domain/volume` | TestExpectedVolumeModelProp drives one expected-volume row through random order-sourcing and shipping events (valid and invalid ids) against the documented rules. |

`TestDepartureModelProp` is the model/state-machine test of the richest aggregate (Departure): one harness method per command, checked after every step against a model (counters, state, version, events) and against the Snapshot/Restore round trip. `TestExpectedVolumeModelProp` and `TestLoadModelProp` do the same for the two other aggregates that carry rules (ExpectedVolume, Load).

## Not covered, and why

- REST handlers beyond the body decoder and NUL detection (kit): they are thin over the use cases; BDD and handler tests cover them. Write use cases over Postgres are covered by the domain models above plus the existing integration tests, not by new properties.
- Consumers run against the in-memory store: Postgres-only failures (serialization, connection loss) cannot occur there, so only the nil / classified-poison outcome of deterministic input is fuzzed (see Observations).
- `PlanPickups` / `PlanLane` local-clock checks use fixed-offset zones (UTC, Sao Paulo, Kolkata, Tokyo). DST zones are covered only for legality (a legal departure after now, exact transit, unique ids); a cutoff inside a spring-forward gap lands later by design of `time.Date`.
- MCP and A2A are read-only (two tools/skills); both are fuzzed on every argument. The MCP JSON-RPC framing belongs to the SDK.
- Projector/outbox relay and the Kafka run loop retries: unit and integration tests.

## Findings

- `decodeStrict` (A2A skills) and `decodeBody` (REST) rejected trailing data with `dec.More()`, which is false before a closing bracket, so a body like `{}}` was accepted. Fixed (the second token must be EOF); regression seeds are in the fuzz targets (`FuzzDecodeStrictAcceptsOnlyOneJSONValue`, `FuzzAnswerRawSkillRequest`, `FuzzDecodeBodyAcceptsOnlyOneJSONValue`).

## Observations (no behaviour changed; for the owner)

- O1. A freshly created `ExpectedVolume` (`volume.Unknown`) has version 0 and its snapshot does not `Restore` (version < 1). That is by design: a version-0 row is new and the first Save writes version 1 (documented on the `version`/`dirty` fields). The model test therefore round-trips every row that has been changed at least once, and asserts that a version-0 row is the untouched UNKNOWN one.
- O2. Consumer fuzz outcome is `nil` or `errPoison` (`DeadLetterInvalid` with a DLQ, as `NewConsumers` wires it) against the memory store; no transient error is reachable from event content there. A real Postgres store can still return transient errors (e.g. a concurrent update), which retry by design.
- O3. Equivalent mutant: the `len(s) != 5` guard in `network.ParseClock` is redundant with `time.Parse("15:04", s)`, which already rejects any other length.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
