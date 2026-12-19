# Mutation testing

> Tool: gremlins v0.6.0, settings in `.gremlins.yaml` (workers 1, timeout coefficient 30, `efficacy: 99`,
> `mutant-coverage: 99`, plain numbers: a quoted value is read as 0 and never gates). Run: `make mutation`
> (every `internal/domain/<pkg>` in turn, the PR gate) and `make mutation-full` (the whole domain, the scheduled run).

## Gates

| Where | What | When |
|---|---|---|
| CI `mutation-fast` | `for pkg in ./internal/domain/*/; do gremlins unleash "$pkg" \|\| exit 1; done` under `ulimit -v 4000000`, timeout 30 min | every push and PR (blocking) |
| CI `mutation` | `gremlins unleash ./internal/domain` under `ulimit -v 4000000` | schedule / dispatch; opens the `harness:red` issue on failure |
| CI `drift` coverage-quality step | the same full run, advisory | weekly |
| `make mutation` | the same per-package loop as `mutation-fast` | locally |

Every class-A package of `PBT.md` ("Model-based coverage") is in the PR loop: departure, load, network, schedule,
volume, plus shared. The shell glob gates a new domain package the moment it exists. The loop was already in place
on develop; this wave added the `ulimit -v 4000000` cap (see below) and measured every package again.

## Per package (gremlins v0.6.0, `go clean -testcache` first, private GOCACHE, macOS)

| Package | Before (develop e3b7b02) killed / lived / not covered | Efficacy / mutator coverage | After (this branch) killed / lived / not covered | Efficacy / mutator coverage |
|---|---|---|---|---|
| `internal/domain/departure` | 59 / 0 / 0 | 100 / 100 | 59 / 0 / 0 | 100 / 100 |
| `internal/domain/load` | 35 / 0 / 0 | 100 / 100 | 35 / 0 / 0 | 100 / 100 |
| `internal/domain/network` | 55 / 0 / 0 | 100 / 100 | 55 / 0 / 0 | 100 / 100 |
| `internal/domain/schedule` | 73 / 0 / 0, 2 TIMED OUT | 100 / 100 | 73 / 0 / 0, 2 TIMED OUT | 100 / 100 |
| `internal/domain/shared` | 32 / 0 / 0 | 100 / 100 | 32 / 0 / 0 | 100 / 100 |
| `internal/domain/volume` | 55 / 0 / 0 | 100 / 100 | 55 / 0 / 0 | 100 / 100 |

All six packages pass the 99/99 gate before and after; no threshold changed. The scores were already at the ceiling,
so the new model tests do not move them: what they add is stronger oracles (exact events, illegal commands,
Restore of re-zoned snapshots, copies, seat conservation in the service) that gremlins' operator mutants do not
probe. 21 hand mutations of rules gremlins cannot generate (a dropped `UTC()`, a shared slice, a swapped rule order,
a skipped inbox claim, a retry loop that does not stop) are all killed; see `PBT.md`.

The two TIMED OUT mutants are `INCREMENT_DECREMENT` on the loop counters at `schedule/pickup.go:47:32` and
`schedule/plan.go:79:32`: the day loop never ends. gremlins counts a timeout as detected. macOS refuses `ulimit -v`,
so locally they stay TIMED OUT; in CI the `ulimit -v 4000000` cap ends them (they count KILLED there), which is why
CI and local killed counts can differ by these two. The cap was missing on develop: a runaway mutant could exhaust
the runner VM and end the job as "The operation was canceled" instead of a verdict.

## Equivalent mutants

None among the gremlins mutants (0 lived). `PBT.md` O3 records one equivalent hand mutation (the redundant
`len(s) != 5` guard in `network.ParseClock`).
