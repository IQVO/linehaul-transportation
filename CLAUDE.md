# linehaul-transportation

harness-template: v4

Retail network, bounded context Linehaul Transportation (Supporting, logistics tier). Turns lanes into scheduled departures (a pickup departure at every vendor node cutoff), keeps each departure's remaining capacity, builds loads of packages and reports when loads depart and arrive.
Consumes node-topology, order-sourcing and shipping-and-tracking events into local read models; calls no sibling at runtime.
Design source of truth: IQVO/warehouse-docs `network/model/model.yaml` (context linehaul-transportation). This service belongs to the retail network, not the warehouse-systems fleet.
This project is a domain-driven design study, not associated with any company: never name a real company, brand or product in code, comments, ADRs, specs, tests or fixtures (README `## Disclaimer`).

Agent authority: every MCP tool and A2A skill declares a level (`com.warehouse/authority` _meta / `authority:L<n>` skill tag; L1 read, L2 recommend, L3 write - ADR 0016).

## Commands
`make check` (fmt, vet, build, lint, unit + handler + BDD; the pre-push gate), `make coverage` (>= 90% over internal/domain + internal/application), `make mutation` (gremlins on every internal/domain/<pkg>, thresholds in .gremlins.yaml strictly below the measurement),
`make arch-test`, `make integration` (testcontainers Postgres + Kafka, needs Docker; build tag `integration`), `make vuln` (needs govulncheck on PATH). Lint: `golangci-lint run --allow-parallel-runners ./...`.
Guides: `python3 scripts/harness/repo_lint.py`, `python3 scripts/harness/guide_lint.py` must stay clean. Never gate a commit on a piped command.

## Layout (hexagonal)
`internal/domain/{shared,departure,schedule,load,network,volume,sortplan,container,misroute}` pure Go; `internal/application/{ports (interfaces only),repository (filters),views,usecases,outbox}`;
`internal/adapters/inbound/{http (chi),kafka (consumers, inbox, DLQ)}`; `internal/adapters/outbound/{postgres,kafka,outbox,clock,ids,memory,repocontract}`; `internal/adapters/kafka/{cloudevents (the ONLY envelope builder),wire}`;
`internal/testing/{pgtest,kafkatest}`; `cmd/api` (composition root, `run(ctx)`); `features/` (godog, never a .go file at the repo root). Migrations are embedded in the postgres adapter.

## Runtime rule
Real PostgreSQL and Kafka only. `DATABASE_URL`, `KAFKA_BROKERS`, `NODE_TOPOLOGY_CONSUMER_GROUP`, `ORDER_SOURCING_CONSUMER_GROUP`, `SHIPPING_AND_TRACKING_CONSUMER_GROUP` are mandatory (boot error naming the variable, before the listener binds).
The outbox relay is always on (`OUTBOX_MAX_ATTEMPTS` default 20, 0 = unlimited). `GENERATE_INTERVAL` (1h) rolls the horizon; `PACKAGES_PER_ORDER` (1) converts orders to packages (A9).
`/healthz` = liveness; `/readyz` = drain gate + Postgres ping + Kafka metadata with an EMPTY non-nil topic list. cmd/** never imports the memory or repocontract packages. No authentication on REST. See docs/docs/overview/runtime.md.

## REST
chi router for every operation of apis/openapi.yaml (lane schedules incl. `retirements`, departures incl. `cancellations` and `PUT .../capacity`, loads incl. `/packages`, `closures`, `dispatches`, `receive`, containers, sort plans) plus /healthz, /readyz.
Every POST/PATCH takes `Idempotency-Key` (table `idempotency_keys`, key is GLOBAL — looked up alone, fingerprint = method + path + body hash, 24h, replays the first response; same key + other request = 409 `idempotency-key-reused`; replay carries `Idempotency-Replayed: true`). List GETs page with `limit` + keyset `cursor`, body `{items,nextCursor}`. Errors are RFC 9457 problem+json, `type` = slug (ADR 0006).

## Events: CloudEvents 1.0 is MANDATORY
type `com.retailnetwork.logistics.linehaul-transportation.<entity>.<Event>` (entity: departure, load, container, sortplan, misroute); dataschema `urn:retailnetwork:linehaul-transportation:events:<Event>:v1`.
Integration events on `retailnetwork.linehaul-transportation.events`: DepartureScheduled, DepartureCapacityChanged, DepartureCancelled, LoadDeparted, LoadArrived (both with `departureKind`, `nodeType`), BookingMoved, BookingFailed, ContainerClosed, PackageMisrouted, SortPlanPublished.
Analytics-only, ONLY on `.analytics`: DepartureDeparted, DepartureArrived, LoadClosed, ContainerLoaded. Subject and Kafka key = aggregate id. Use internal/adapters/kafka/cloudevents only. Transactional outbox: aggregates + outbox rows in ONE Postgres transaction.
Consumed (full-type dispatch, inbox `processed_events`, DLQ): node-topology Node*/Lane*, order-sourcing Fulfillment{ReleasedToNode,Reassigned,Locked,Cancelled}, shipping-and-tracking LabelIssued/LabelVoided (ADR 0003, 0007).
A new event: domain struct + apis/asyncapi.yaml + ADR 0004 `type:` line in the SAME commit + encoder payload + golden test (.claude/skills/how-to-add-an-integration-event).

## Domain
Aggregates, invariants and assumptions A1-A30 are in docs/adr/0002; outbox/relay/cap in 0005; HTTP, idempotency, readiness in 0006; consumers in 0007. Bookings happen at FulfillmentLocked for PICKUP departures and at AddPackage for line-haul and air legs (G15); a refused or cancelled booking is rebooked on the next departure from the same origin or fails (G14). The node never changes after lock.

## Workflow
GitFlow: feature/* -> PR into develop, CI green before merge, never push develop or main. lefthook: pre-commit fmt/vet/lint, pre-push `make check`. Commit and push after each step.
Deploy: `charts/linehaul-transportation` (api only; refuses to render without database, `kafka.brokers` and the three `config.*ConsumerGroup`; grace period must exceed drain delay + 20 s; `helm lint`/`ct lint`, `tests/render_test.sh`, `tests/test_service_selectors.py`).

A2A: `cmd/a2a` (port 8093) is this context's read-only Agent2Agent agent, skills `list_departures` (read), `get_departure` (read), decided in `docs/adr/0011-a2a-inbound-adapter.md`; delegation only (facts stay CloudEvents on Kafka), unauthenticated like REST and MCP; rules in `.claude/rules/fleet/a2a.md`.

<!-- harness:system-assets:start (generated by tools/migrate_v4.py in warehouse-harness-template; do not hand-edit) -->
## System assets: every contract change produces a new asset

A change to a REST API, an event (channel, type, payload), an MCP tool, an A2A skill, or a call this context makes or an event it consumes is only done when the release that carries it has its folder `system/<version>/` on develop. Order: merge the change, release, deploy, then build the folder with the `system-assets-release` skill and PR it. Update `system/interactions.overlay.yaml` in the SAME PR as the integration change. The fleet `harness-health` report flags a release without its folder.
<!-- harness:system-assets:end -->

<!-- harness:scoped-rules:start (generated by tools/migrate_v3.py in warehouse-harness-template; do not hand-edit) -->
## Scoped rules and harness

Claude Code loads each rule below automatically when you touch the matching paths. OpenCode and Codex do NOT: read the rule BEFORE editing matching files.

| When touching | Read |
|---|---|
| `internal/adapters/**/kafka/**`, `internal/adapters/outbound/outbox/**`, `apis/asyncapi*` | `.claude/rules/integration-events.md` |
| `internal/adapters/inbound/http/**`, `apis/openapi*.yaml`, `apis/openapi/**` | `.claude/rules/rest-api.md` |

Hooks (`scripts/harness/hook.py`, wired for Claude Code, Codex and OpenCode) block pushes to develop/main, `--no-verify`, bare `rm -rf`, and edits to generated files, and feed gofmt/vet findings back after each edit. Before saying "done" run `make check-fast`; the full gate is `make check-all`. `HARNESS_OFF=1` disables the hooks when debugging the harness itself.
<!-- harness:scoped-rules:end -->
