---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

The decisions of `linehaul-transportation`, in the order they were taken. The ADR
bodies are immutable; a changed decision gets a new ADR that supersedes the old
one. The *Status* column is copied from each ADR's own `## Status` section.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](./0001-linehaul-transportation-bounded-context.md) | Linehaul Transportation is a bounded context of the retail network | Accepted (bootstrap) |
| [0002](./0002-aggregates-and-invariants.md) | the Departure, LaneSchedule and Load aggregates, their invariants and the assumptions the model left open | Accepted (2026-10-23) |
| [0003](./0003-consumed-contracts-and-local-read-models.md) | consumed contracts, local read models and relationships | Accepted (2026-10-23) |
| [0004](./0004-cloudevents-envelope-and-type-catalogue.md) | CloudEvents envelope and type catalogue | Accepted (2026-10-23) |
| [0005](./0005-outbox-relay-and-attempt-cap.md) | the outbox relay, its attempt cap and the CloudEvents encoder | Accepted (2026-10-23) |
| [0006](./0006-http-adapter-idempotency-and-readiness.md) | the HTTP adapter, Idempotency-Key, problem types and readiness | Accepted (2026-10-23) |
| [0007](./0007-kafka-consumers-inbox-and-dead-letters.md) | the Kafka consumers, the inbox and the dead letters | Accepted (2026-10-23) |
| [0008](./0008-mcp-server-adoption.md) | a read-only MCP server | Accepted (2026-10-24) |
| [0009](./0009-console-remote.md) | the console remote (linehaul_mfe) — a read-only screen over the existing REST | Accepted (2026-10-24) |
| [0010](./0010-fleet-observability-standard.md) | the fleet observability standard: trace-correlated logs, OTLP metrics and traces, the `linehaul.loads.dispatched` counter | Accepted (2026-10-26) |
| [0011](./0011-a2a-inbound-adapter.md) | the A2A inbound adapter: a read-only Agent2Agent agent over the departure reads | Accepted (2026-10-30) |
| [0012](./0012-adopt-the-fleet-rest-api-guideline.md) | adopt the fleet REST API guideline: noun routes, global Idempotency-Key with 409 reuse, keyset paging | Accepted (2026-11-01) |
| [0014](./0014-consolidated-follower-lock-books-nothing.md) | a follower lock books nothing: one merged package books one package | Accepted (2026-11-10) |
| [0015](./0015-every-problem-type-has-a-replay-class.md) | every problem type has a replay class; a retryable refusal is not stored under its Idempotency-Key | Accepted (2026-11-20) |
| [0016](./0016-agent-authority-levels.md) | agent authority levels on every MCP tool and A2A skill (AS-1) | Accepted (2026-12-06) |
| [0017](./0017-retry-failed-booking.md) | a failed booking is retried when room appears (policy RetryFailedBooking); amends ADR 0002 A14 | Accepted (2026-12-13) |
| [0018](./0018-a-closed-lane-cancels-its-departures.md) | a closed lane cancels its future scheduled departures (reason LANE_CLOSED) and rebooks them; amends ADR 0002 A12 | Accepted (2026-12-13) |
| [0019](./0019-consumers-wait-for-their-topics-before-joining.md) | the three Kafka consumers wait for their topic to exist before building their reader and joining their group (kafka-go joins inside `NewReader`; a topic missing then is never picked up): metadata poll, 250 ms to 5 s backoff, no upper bound, never creates the topic, `/readyz` unchanged; red-first integration test | Accepted (2026-12-13) |
| [0020](./0020-fleet-observability-standard-v2.md) | fleet observability standard v2: Postgres, producer and agent spans, one HTTP chain with probes excluded, decode errors that never quote a payload; amends ADR 0010 | Accepted (2026-12-25) |
| [0021](./0021-sort-plans-containers-and-misroutes.md) | sort plans, containers and misroutes; the delivery station of a package is copied from `LabelIssued` | Accepted (2026-12-25) |
