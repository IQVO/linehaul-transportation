# ADR 0016: agent authority levels on every MCP tool and A2A skill (AS-1)

## Status

Accepted (2026-12-06). Adopts Agentic Standard v2 rule AS-1 (warehouse-docs `docs/architecture/agentic-standard.md` and
`agentic-coordination.md`; fleet rule `agents/fleet/agent-authority.md`). Amends nothing in [ADR 0008](./0008-mcp-server-adoption.md) or
[ADR 0011](./0011-a2a-inbound-adapter.md): no tool or skill is added, removed or renamed, no annotation changes, no input or output schema
changes. ADR 0013 is not used by this repository.

## Context

The fleet capability graph (warehouse-docs `docs/architecture/agent-capability-graph.json`) lists every MCP tool and A2A skill with
the authority level it declares, so an orchestrating agent (and the human reviewing its plan) can tell a read from a recommendation from a
write before it calls anything. The two MCP tools of `cmd/mcp` (`get_departure`, `list_departures`) and the two A2A skills of `cmd/a2a`
(same names) declared nothing and were listed as `unclassified`.

AS-1 levels: **L1** reads facts and changes nothing; **L2** is a read-only recommendation or proposal (`readOnlyHint: true`, raises no
event); **L3** changes state (idempotency key, accountable caller); **L4** is an autonomous write with no human gate and needs an ADR that
grants it. The level is a declaration for callers and reviewers, not access control: both surfaces stay unauthenticated like REST
(fleet decision).

## Decision

1. **Every MCP tool declares exactly one level** in its `tools/list` `_meta` under the key `com.warehouse/authority`
   (`Meta: readAuthorityMeta()` on each `mcp.Tool`, `internal/adapters/inbound/mcp/authority.go`). Only the level in use, `L1`, is
   declared as a constant: the repo's `unused` and `unparam` linters fail on dead constants and constant parameters, so the helper takes
   no level argument. A future L2 or L3 tool adds its constant and turns the helper into `authorityMeta(level)`.
2. **Every A2A skill carries exactly one `authority:L<n>` tag** on the Agent Card (`internal/adapters/inbound/a2a/server.go`); the
   existing `read` tag stays.
3. **The levels:**

   | Surface | Name | Level | Why |
   | --- | --- | --- | --- |
   | MCP tool | `list_departures` | L1 | `Deps.listDepartures` calls only `DepartureReader.ListDepartures`; `readOnlyHint: true`; returns stored facts, no ranking or advice |
   | MCP tool | `get_departure` | L1 | `Deps.getDeparture` calls only `DepartureReader.GetDeparture`; `readOnlyHint: true` |
   | A2A skill | `list_departures` | L1 | same `ListDepartures` use case; tagged `read`; "Persists nothing" |
   | A2A skill | `get_departure` | L1 | same `GetDeparture` use case; tagged `read`; "Persists nothing" |

   No tool or skill is L2: none returns a recommendation (the remaining capacity of a departure is a stored fact, not a choice made for
   the caller). None is L3: the MCP `Deps` holds no write use case (`TestMCPServerIsReadOnly`) and the A2A executor dispatches only the
   two reads. No `readOnlyHint` needed correcting: both tools already declared `true`.
4. **Fitness tests.** `TestEveryAgentToolDeclaresAuthority` in `internal/adapters/inbound/mcp` lists every tool over the real in-memory
   session and asserts exactly one valid level per tool, `readOnlyHint: false` implies L3, `readOnlyHint: true` implies L1 or L2, and the
   level equals the table above; its namesake in `internal/adapters/inbound/a2a` asserts the same over the Agent Card (tag `write`
   implies L3, otherwise L1 or L2). Each has a sensor test proving it fails on a missing, duplicated, unknown or contradicting level. The
   MCP golden `testdata/tool_registry.golden.json` pins the `_meta` of both tools.

## Consequences

- The capability graph lists this context's four agent entry points as L1 once its catalogue is refreshed.
- A new tool or skill cannot merge without a level: the fitness tests fail on a missing declaration and on an unknown name, so the PR
  that adds it updates the table above.
- Only the AS-1 declaration is adopted here; the stateless MCP handler, resources and prompts of the reference implementation
  (product-master ADR 0014) are not part of this decision.
