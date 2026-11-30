# Proposal

## Why

The Go engine shares one process between the one-second bot scheduler and backtest replays, and three steady-state costs scale with history rather than with current work: the simulated order book retains every order ever placed and copies the open book on each helper call, long backtests materialize the full candle window plus one equity point per candle, and the idle scheduler issues five to six PostgreSQL reads per second even with zero bots. On the production 512 MB engine container this risks memory pressure during near-cap replays and needless database load during idle operation.

## What Changes

Delivered in three phases, each independently verifiable and preserving observable replay and scheduling behavior.

- **Phase 1 — order book allocations (issue #53).** Stop retaining closed simulated orders; size strategy snapshots to the open book; iterate the open slice in place instead of copying it; compute reserved buy notional once per admission check. Preserve insertion order, deterministic order IDs, fill sequence, same-candle eligibility, and admission/reservation decisions.
- **Phase 2 — replay peak memory (issue #55).** Profile a near-cap replay first and record candle, equity, and fill attribution. Release fetched candles before reload and bound the cold-cache persist batch. Compute drawdown during replay. If the profile shows full-window retention would exceed the engine budget, introduce bounded candle pages with gap validation across page boundaries; otherwise record the measured margin and the deliberate skip. Preserve exact decimal metrics, chart sample positions (including early exits), close-only fills, cancellation, progress, and all run limits.
- **Phase 3 — idle scheduler reads (issue #54).** Measure the steady-state statement count, then consolidate the per-second reconcile, live-discovery, and due-bot reads into two bounded scheduler-input reads: reconcile candidates before applying them, and dispatch inputs afterwards. Serve market-feed symbols from the dispatch read. Preserve the one-second due check with a fresh stored interval, reconciliation before dispatch, restart grace, stale pauses, pending cleanup, cancellation retries, live discovery, startup reconciliation, and live sync cadence.

No user-facing or wire-format breaking changes. API changes are internal to the engine module: the unused exported `AllOrders` and `OpenOrdersBefore` methods are removed, and `CalculateMetrics` now receives a drawdown summary. No live-trading gate, risk check, or safety behavior changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `backtesting`: add a requirement that retained candle memory stays within the engine container budget, using paged replay where full-window retention would exceed it, without changing metrics, fill sequence, or equity sample positions.
- `bot-runtime`: add a requirement that the idle scheduler performs a bounded number of database reads per pass while keeping the one-second due check, stored-interval re-read, and reconciliation-before-dispatch ordering.

## Impact

- `engine/internal/backtest/orderbook.go`, `riskguard.go`, `engine.go`
- `engine/internal/backtest/store.go`, `result.go`, `fetcher.go`, `candle.go` (phase 2)
- `engine/internal/runtime/runtime.go`, `runtimestore.go`, `livestore.go`, `engine/internal/store/postgres/store.go`, `live.go`, `engine/main.go` (phase 3)
- Engine benchmarks in `engine/internal/backtest/bench_internal_test.go` and `engine/internal/runtime/bench_internal_test.go`
- `docs/backtesting.md`, `docs/engine.md`, and `docs/runtime.md`
- Golden replay and sweep fixtures under `tests/golden/engine/` must remain byte-identical apart from elapsed time
- Local measurement uses the Compose PostgreSQL via `RUNTIME_TEST_DSN`; production engine container is capped at 512 MB
