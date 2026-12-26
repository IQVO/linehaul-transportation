# ADR 0020: Fleet observability standard v2

## Status

Accepted (2026-12-25). Amends ADR 0010.

## Context

ADR 0010 gave the three binaries telemetry, trace ids in logs, a server span per request and a consumer span per
message. It left Postgres, the relay publish, dead-letter publishes and MCP tool calls invisible, instrumented
`/readyz`, and let the CloudEvents SDK's decode errors, which quote the whole payload, reach logs.

## Decision

- Every `pgxpool` is traced by `otelpgx` (child spans, statement text only, never argument values) and reports its pool
  statistics; `outbound/pgtrace` reduces query errors to their SQLSTATE.
- One producer span `<topic> publish` per published message: the relay parents it to the trace the outbox stored, a
  dead-letter publish to the failed consume span. The message carries that span's `traceparent`.
- Consume-loop logs and dead-letter publishes stay on the failed attempt's trace; a message committed past because it
  can never be applied marks its consumer span as an error.
- One span per MCP `tools/call` (including calls the SDK refuses) and per A2A message. Span names take only advertised
  tool and skill ids, otherwise `unknown`; no client text is recorded.
- One HTTP chain, `internal/adapters/httpobs.UseObservability`, on REST, MCP and A2A; `/healthz` and `/readyz` produce
  no span, metric or log line.
- A decode failure is described (offset, field, attribute names), never quoted. Validation and Postgres errors are
  logged, spanned and written to `x-dlq-error` as a fixed reason.
- `cmd/api` logs on stdout like the other binaries.
- A fitness test fails on a JSON log handler without trace ids or a `pgxpool` without a tracer.

This service makes no outbound HTTP call, so there is no client transport to wrap.

## Consequences

The `x-dlq-error` header of an undecodable message now holds the description instead of the SDK text; the payload is
still in the dead-lettered message itself. The static nginx frontend has no browser telemetry.
