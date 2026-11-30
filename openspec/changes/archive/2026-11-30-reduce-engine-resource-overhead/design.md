# Design

## Context

See `proposal.md` for motivation. Current state that shapes the approach:

- `SimulatedOrderBook` keeps `orders` (every order ever placed) and `byID`, while all helpers read only the open set. `inputFor` preallocates capacity from the full history and is called two to five times per candle.
- `Store.LoadCandles` returns the whole window at once. `Engine.RunContext` retains one `EquityPoint` per processed candle and computes drawdown only after the loop. `decimal.Decimal` wraps an arbitrary-precision `*big.Int`, so each candle and equity point owns heap allocations.
- `RunScheduler` performs five reads per pass (`reconcile` ×3, live discovery ×1, due check ×1) plus a feed-symbol read every two seconds, in the order reconcile → live sync → due dispatch.
- Equity sample positions are `round(i*(N-1)/(max-1))` over the final processed count `N`, so early exits make `N` unknown during replay.
- `engine_test.go` calls `RunContext(ctx, cfg, candles, progress)` directly, and `docs/backtesting.md` promises missing spans are fetched and interior gaps fail only after that retry.
- Go tests run through `cd engine && make test`; Postgres-backed tests, parity, and benchmarks need `RUNTIME_TEST_DSN`.

## Goals / Non-Goals

**Goals:**

- Retained order-book state and per-candle allocations scale with open orders, not order history.
- Near-cap backtest peak memory stays within the engine container budget, using paging when full-window retention would exceed it.
- Idle scheduler database reads drop to a fixed two consolidated reads per pass.
- Byte-identical replay metrics, fills, strategy state, and equity samples; unchanged scheduling decisions.

**Non-Goals:**

- Changing strategy evaluation, fill matching, risk thresholds, live gating, or any bot behavior.
- Introducing a second replay pass or changing the chart sample algorithm.
- Adding database indexes or schema migrations unless a measured query plan requires it.
- Capping decimal precision or reworking the fetch protocol beyond the existing recovery path.

## Decisions

### Phase 1: open-only order book

- Remove `orders` and `byID`; keep `open` and `openByID`. `Cancel` looks up `openByID`; the fill loop uses `openByID` before `ApplyMatch` removes the order. Closed orders become unreachable and are collected.
- `AllOrders()` is removed: it has no caller in non-test code and no test caller. This is an internal-package API change only.
- Internal helpers iterate `b.open` directly instead of calling `OpenOrders()` (which copies). `OpenOrders()` remains an exported defensive copy for external callers only.
- `Matches` builds the `execution.Order` slice in one pass with capacity `len(b.open)`, filtering eligibility inline; the intermediate `eligible` slice is deleted.
- `inputFor` uses `len(b.open)` capacity and iterates `b.open`.
- `CheckOrder` computes `OpenBuyNotional()` once and reuses it for the fee.
- Rationale: every decision depends on open orders and counters, never on history. Determinism (insertion order, `backtest-<n>` IDs, fill sequence) is unaffected.
- Alternative rejected: pooling/reusing order structs adds lifetime hazards for marginal gain over dropping history.

### Phase 2: profiled replay memory

1. **Measure first.** Add a near-cap synthetic benchmark (200k candles, a grid that fills and replaces regularly) reporting `allocs/op`, `ns/op`, and heap; run a near-cap executable under `/usr/bin/time -v` for peak RSS with cold and warm caches. Attribute candle, equity, and fill memory, and record the table plus a go/no-go on paging and the equity path before changing the replay loop. The requirement is the memory outcome; the profile selects whether paging is needed and its page size.
2. **Cold-cache measurement.** Move fetch-and-persist into a helper so the fetched slice is not kept live across reload, and measure cold-cache peak RSS as the evidence for the cold-cache half of the requirement. This is a defensive scope; liveness may already make the slice collectable, so the measurement decides whether it matters.
3. **Incremental drawdown (always).** Track peak, worst drawdown, and worst percent while appending each equity point; pass the summary to `CalculateMetrics`. Arithmetic stays exact decimal and matches the current post-loop scan, including the first-point peak and the empty-series case.
4. **Candle paging when full-window retention would exceed the budget.**
   - Add a `CandleSource` iterator (`Next(ctx) ([]Candle, bool, error)`) implemented by the store with `WHERE open_time > $last ORDER BY open_time LIMIT $page`, page size defaulting to the existing 5,000 fetch window.
   - Keep `RunContext(ctx, cfg, []Candle, progress)` unchanged and add a source-based entry point used by the store; `RunContext` delegates through a slice source so `engine_test.go`, golden fixtures, sweeps, and unit tests are untouched. Progress uses the expected candle count, not the current page length.
   - Contiguity is validated per page against the expected next open time, producing the existing gap message. A zero-row first page reports `No historical data` as today, which `ExecuteRun` treats like a gap.
   - `ExecuteRun` classifies an empty-cache or mid-replay gap as recoverable, fetches and persists once, then restarts the replay once. State is in-memory only, so this preserves "fetch before persisting results" without a preflight scan. A second failure surfaces the original error.
   - Keep the existing run timeout, `max_fills`, cancellation, and progress updates. Duration reflects the attempt that completed. A near-end gap restarts the replay under the same `runCtx`, so a retry can consume most of the remaining timeout and progress written during the first attempt may rewind; a near-end gap must still complete within `job_timeout`.
5. **Equity retention, measured decision.**
   - Exact early-exit sampling requires O(N) retention or a second replay. A streaming 1000-point sampler is rejected because it cannot reproduce indices for an unknown final `N`, and a second replay is rejected for CPU and `max_fills` interaction.
   - If equity is a meaningful share of peak memory, retain points in a compact form that preserves arbitrary precision (for example time plus an unmodified coefficient/scale with per-point heap avoided by struct-of-slices storage). Never cap the coefficient to a fixed width.
   - Verify byte-identical equity strings against the in-memory replay, not just equal numeric values.
   - If paging alone brings peak RSS comfortably under the 512 MB container limit, leave the equity representation unchanged and record the margin.

### Phase 3: two consolidated scheduler reads

- Extract the per-pass sequence into `schedulerPass(ctx)` so benchmarks and tests exercise exactly the production order: reconcile → live sync → due dispatch.
- Add `ReconcileSnapshot` and `DispatchSnapshot` values plus a `SchedulerSnapshotStore` capability implemented by `*postgres.Store`.
  - The pre-reconcile read returns reconcile candidates.
  - The post-reconcile read returns stopped bots with open orders, running bots (id, last successful tick, interval), due bot ids, live bot ids, and feed symbols.
  - One statement and one row per snapshot; `jsonb` for the per-bot arrays.
- `RunScheduler` uses snapshots when the runtime store implements the capability; otherwise it falls back to the existing per-concern reads so fakes and pools keep working. `Reconcile` keeps startup `syncAllLiveOrders(force=true)` and its separate discovery read.
- Reading the stopped-bot set and dispatch inputs after reconciliation preserves today's ordering: a bot stopped in this pass whose synchronous cancel failed is still retried in the same pass, and a bot moved to running by reconcile is visible to live sync and due dispatch in the same pass. The stop retry and stale pause run after the dispatch read, so they return the ids they resolved and those ids are removed from the due and live lists; that matches the old read-after-write order instead of starting a tick for a bot paused in the same pass. This costs two statements per pass instead of one, still bounded and independent of bot count.
- `reconcile` is split into a loader and an applier so the pre-reconcile snapshot feeds the same decision logic. Startup-only auto-resume remains an extra pass-local query until the first successful pass, unchanged.
- `FeedSymbols` returns the symbol set from the latest dispatch snapshot, falling back to a direct query before the first pass; `runMarketSymbols` keeps its 2s cadence but stops issuing its own read.
- Alternative rejected: one pre-reconcile read with a one-pass dispatch lag. It would weaken the existing guarantee that reconciliation and dispatch observe the same pass.
- Alternative rejected: slowing the reconcile or discovery cadence. It would delay restart recovery and live discovery, and the issue explicitly requires preserving them.

## Measurement Log

### Phase 1 baseline (2026-11-30)

`BenchmarkLongReplayGridReplacements`: 16,000 triangular candles (90-110, 1 spacing), 10 levels per side, 8,000 fills per run. The host has no `make`, so the Makefile's Docker invocation was run directly:

```bash
docker run --rm -v "$PWD/..:/src" -w /src/engine \
  -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod -e RUNTIME_TEST_DSN \
  golang:1.24-alpine go test -run '^$' \
  -bench BenchmarkLongReplayGridReplacements -benchmem ./internal/backtest
```

| Revision | ns/op | fills/op | B/op | allocs/op |
|---|---:|---:|---:|---:|
| Baseline (history-retaining book) | 6,835,955,479 | 8,000 | 13,385,067,792 | 45,577,808 |
| Phase 1 (open-only book) | 1,776,248,820 | 8,000 | 1,640,983,688 | 44,385,768 |

Phase 1 delta: time -74%, bytes allocated -88%, allocations -2.6%. The large byte drop comes from `inputFor` and grid snapshots no longer copying the full order history on every candle; allocation count is nearly flat because one `execution.Order` slice is still built per snapshot. The phase 1 row was measured with `-benchtime=1x` on the same host and toolchain.

### Phase 2 near-cap profile (2026-11-30)

`TestNearCapProfile` with `BACKTEST_PROFILE=1`: 200,000 candles, 10 levels per side, `WithMaxFills(1_000_000)`, window starting 2021-01-01 so the store's `candleWindow` does not clamp to `now()`. Every mode uses `benchmarkLongCandles`, so the replay workload is identical across modes. Each mode ran three times as a compiled test binary in a fresh process; the table reports the median `vm_hwm` from `/proc/self/status`, cross-checked against GNU time's maximum RSS.

| Mode | Phase | heap_alloc MB | heap_sys MB | total_alloc MB | vm_hwm MB |
|---|---|---:|---:|---:|---:|
| engine | after replay | 33.5 | 239.6 | 19,624.2 | 255.2 |
| warm | after reload | 65.9 | 139.5 | 1,186.1 | 154.6 |
| warm | after replay | 33.6 | 335.5 | 20,756.6 | 358.0 |
| cold | after reload | 65.9 | 143.5 | 1,186.1 | 156.6 |
| cold | after replay | 33.6 | 335.5 | 20,756.7 | 355.3 |
| helper | after load-or-fetch | 65.9 | 139.6 | 1,205.9 | 153.6 |
| helper | after replay | 33.6 | 335.5 | 20,776.5 | 356.7 |

All 200k replays produced 100,000 fills. Peak RSS is 255 MB engine-only and 355-358 MB through the database loader, all below the 512 MB container budget. The helper mode drives `loadOrFetchCandles` with a generating fetcher, so the fetch-persist-reload path and the fetched-slice release are exercised; its after-load peak (153.6 MB) shows the fetched slice is not retained alongside the reloaded window.

Gate decision: **full paging is not selected.** Retained candles are about 66 MB after reload; the cold-cache persist was the largest loader-side term before chunking (a single `pgx.Batch` of 200,000 inserts at 343.5 MB peak in a single pre-change run), and the remaining loader peak is dominated by transient replay allocations (~200 MB) and the reloaded candle slice. Paging would remove at most the 38-66 MB candle slice and would not touch those terms, so it does not justify its cross-page gap and recovery complexity. The bounded-memory requirement is met without it. Equity compaction is not needed because the stored curve is already downsampled to 1,000 points and the engine's heap after replay is 33.5 MB.

After task 2.2, the cold-cache persist is chunked into 5,000-row batches and the fetch lives in its own function, so the fetched slice is unreachable before reload. The persist phase fell from the 343.5 MB single-run pre-change peak to 103.9 MB, and the cold-cache maximum is 355.3 MB against the 512 MB budget (31% headroom).

Replay duration and scheduler impact (same 200k window, engine-only mode unless noted):

| Measurement | Result |
|---|---:|
| Replay duration (engine mode) | 24.8 s |
| Replay duration (cold/warm loader) | 28.1 / 28.5 s |
| Concurrent replay duration | 25.1 s |
| Scheduler due-read samples during replay | 2,007 |
| Due-read p50 / p95 / max | 0.4 / 2.6 / 12.4 ms |

The concurrent run kept 10 one-second paper bots due in PostgreSQL while the replay ran in the same process; the due read is the first step of tick dispatch. Full end-to-end tick-start p95 with ten bots is measured in phase 3 (task 3.5).

### Phase 3 scheduler reads (2026-11-30)

`BenchmarkSchedulerPassIdle`, `BenchmarkSchedulerPassTenRunning`, and
`BenchmarkSchedulerPassFallbackIdle` measure one scheduler pass with the pgx
tracer. The fallback benchmark hides the snapshot capability, so it measures the
pre-change per-concern path in the current code.

```bash
docker run --rm --network trading-bot_default -v "$PWD/..:/src" -w /src/engine \
  -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod \
  -e RUNTIME_TEST_DSN='postgres://postgres:secret@postgres:5432/trading_bot_test?sslmode=disable' \
  golang:1.24-alpine go test -run '^$' -bench 'BenchmarkSchedulerPass' -benchmem -benchtime=20x ./internal/runtime
```

| Revision | Bots | ns/pass | statements/pass | statements/min |
|---|---:|---:|---:|---:|
| Fallback (pre-change reads) | 0 | 1,534,328 | 5.0 | 300 |
| Snapshot | 0 | 1,227,744 | 2.0 | 120 |
| Snapshot | 10 running | 2,539,537 | 2.0 | 120 |

The feed-symbol refresh previously added one read every two seconds, so the
pre-change steady state was about 330 statements/min with zero bots; after the
change it is 120/min (-64%), and `TestSchedulerPassUsesTwoSnapshotReads` verifies
that `FeedSymbols` issues no additional statement once the dispatch snapshot is
cached.

Two-read dispatch latency with ten due bots (`TestSchedulerSnapshotDispatchLatency`,
200 samples): p50 0.40 ms, p95 0.60 ms, max 1.05 ms. This is a proxy for
tick-start delay: it times the two scheduler-input reads, not the goroutine and
database work inside a tick. Portions of the pass before dispatch are therefore
sub-millisecond at the p95.

The test database holds no bots or orders during measurement, so default
`EXPLAIN` plans are sequential scans, which is correct for empty tables. Forcing
`enable_seqscan=off` confirms the predicates are indexable, not that the planner
will prefer those indexes at scale: the due read can use the existing
`bots_user_id_status_index` for its status predicate, and the stopped-bot join
can use `orders_bot_id_closed_at_index` for `bot_id`. A status-only predicate
cannot range on a `(user_id, status)` composite, so this is evidence of
usability, not a plan guarantee. No new index is required at current scale.

## Risks / Trade-offs

- **A missed history dependency in the order book** → golden replay, sweep, opposite-fill, and parity suites must pass unchanged; add a focused test that a canceled/filled order is no longer retained.
- **Cold-cache persist batch** → chunked into 5,000-row batches in task 2.2; the persist phase dropped from 343.5 MB to 103.9 MB peak RSS.
- **A profile no-go leaves the spec outcome unmet** → the go/no-go includes cold and warm peak RSS against the container budget, so a no-go is only recorded when the measured peak already satisfies the requirement.
- **Scheduler snapshot is one failure domain per phase** → a failing consolidated query fails the whole pass, same as today's failing read; log error type as today and keep per-concern fallbacks for test stores.
- **Snapshot read cost** → the `StoppedBotsWithOpenOrders` join is the likely expensive part; measure query time and explain plans, not only statement counts, before declaring success.
- **Feed symbols become up to one pass stale** → already true at the current 2s cadence; document the bound.
- **Memory numbers vary by machine** → record medians of at least three runs and compare relative change; absolute RSS is advisory.

## Migration Plan

No schema or data migration. Merge phases in order; each phase is independently revertible. Live trading stays disabled in test and local work. Rollback is a branch revert; no persisted backtest or bot state format changes.

## Open Questions

- Page size and equity compaction are settled by the phase 2 profile: paging is not selected and the equity representation stays as-is. Neither changes the specs or remaining tasks.
- Whether CI should run the Postgres-backed scheduler benchmark is deferred; the change records local before/after numbers and keeps benchmarks opt-in via `RUNTIME_TEST_DSN`.
