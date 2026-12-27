---
paths:
  - "internal/adapters/inbound/http/**"
  - "apis/openapi*.yaml"
  - "apis/openapi/**"
---

# REST API (inbound adapter)

Route -> use case, kept in sync with `apis/openapi.yaml` (routes are registered in `internal/adapters/inbound/http/server.go` `NewRouter`,
handlers in `handlers.go`, wired in `cmd/api/main.go`):

- `POST /lane-schedules` -> `DefineLaneSchedule` (201 created, 200 replaced)
- `POST /lane-schedules/{laneId}/retirements` -> `RetireLaneSchedule`
- `GET /departures?origin=&destination=&from=&to=&limit=` -> `ListDepartures` (`{"departures":[...]}`)
- `GET /departures/{departureId}` -> `GetDeparture`
- `POST /departures/{departureId}/cancellations` -> `CancelDeparture` (body `{"reason"}`)
- `PUT /departures/{departureId}/capacity` -> `ChangeDepartureCapacity` (body `{"capacityPackages"}`)
- `POST /loads` -> `OpenLoad` (201, body `{"departureId"}`)
- `POST /loads/{loadId}/packages` -> `AddPackage` (body `{"trackingNumber"}`)
- `POST /loads/{loadId}/closures` -> `CloseLoad`, `POST /loads/{loadId}/dispatches` -> `DispatchLoad`, `POST /loads/{loadId}/receipts` -> `ReceiveLoad`
- `PUT /sort-plans/{nodeId}/{date}` -> `PublishSortPlan` (201 created, 200 replaced; idempotent, unkeyed), `GET` -> `GetSortPlan` (ADR 0021)
- `POST /containers` -> `OpenContainer` (201), `GET /containers/{containerId}` -> `GetContainer`, `POST /containers/{containerId}/packages` -> `AddPackageToContainer`, `POST /containers/{containerId}/closures` -> `CloseContainer` (ADR 0021)
- `GET /healthz` (liveness), `GET /readyz` (readiness): not business operations.

## Conventions

- **Errors** are RFC 9457 `application/problem+json`: `type` is `https://retailnetwork.example/problems/<slug>` (catalogue in
  `internal/adapters/inbound/http/errors.go`), plus `title`, `status`, `detail`, `instance`. Shared: `not-found` 404, `illegal-transition` 409,
  `concurrent-update` 409, `validation-failed` 422; one slug per model `Err...` (`departure-full`, `departure-closed`, `lane-closed`,
  `package-already-loaded`, `load-over-capacity`, `load-already-exists`, `invalid-departure-times`, `overlapping-slots`, `package-misrouted`); an unmapped error is
  an opaque 500 `internal-error`. A new `Err` needs a catalogue row, an OpenAPI mention and a case in `handlers_test.go`.
- **Idempotency-Key** is required on all eight POST routes (`idempotency.go`; `PUT .../capacity` is idempotent by method and unkeyed): a global key,
  fingerprint `sha256(method, path, body)`; same key + same request replays the first response when it is final for the request (a 2xx or a FINAL
  refusal, or the OUTCOME refusal `package-misrouted`, ADR 0021; header `Idempotency-Replayed: true`); a RETRYABLE refusal releases the key and a retry runs again (ADR 0015: every problem type declares its
  `replay` class on its catalogue entry in `errors.go`, a new one without a class fails `TestEveryProblemTypeDeclaresAReplayClass`, and the class table of
  ADR 0015 and the RETRYABLE list of the `Idempotency-Key` text in `apis/openapi.yaml` are held equal to the catalogue); same key + other request is 409
  `idempotency-key-reused` while the key holds a stored answer, missing key 400 `idempotency-key-required`, a key not 1-128 printable ASCII 400
  `idempotency-key-invalid`, keys live 24 h in `idempotency_keys`. A new state-changing route registers through `Server.keyed`, never `r.Post`.
- **NUL** (U+0000) is rejected before anything else (`nul.go`): 404 `resource-not-found` in the path, 400 `malformed-request` elsewhere. A body
  above 64 KiB is 413 `request-body-too-large`.
- Bodies are decoded strictly (`decodeBody`): unknown fields are 400 `malformed-request`; a value the domain refuses is 422.
- **Handlers hold no business logic**: decode, call a use case, encode the view.
- **Auth**: none. REST is unauthenticated, as in the rest of the network (`internal/architecture/fitness_test.go`
  `TestNoAuthMiddlewareReintroduced` keeps it so).
- Unit tests (`handlers_test.go`) run the real use cases over the memory test doubles; the real middleware is proven on Postgres in
  `idempotency_integration_test.go`, the whole binary in `cmd/api/e2e_integration_test.go`.
