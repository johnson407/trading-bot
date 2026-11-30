# Tasks

## 1. Phase 1 - Order book allocations (issue #53)

- [x] 1.1 Add `BenchmarkLongReplayGridReplacements` to `engine/internal/backtest/bench_internal_test.go` (oscillating prices that repeatedly fill and replace grids) reporting `allocs/op`, `ns/op`, and heap; verify `cd engine && make bench` prints the benchmark (not skipped) and record the baseline in `design.md`.
- [x] 1.2 Remove `orders` and `byID` from `SimulatedOrderBook`, route cancellation and fill lookup through `openByID`, and delete the unused `AllOrders`; verify with a focused test that a filled/canceled order is no longer retained and that order IDs remain `backtest-<n>` in placement order.
- [x] 1.3 Iterate `b.open` directly in `OpenBuyNotional`/`ReservedSellQuantity`/`OpenCount`/`HasOpenAtPrice`/`OpenForSequence`/`Matches`/`cancelAll`, build `Matches` and grid snapshots in one pass, and size `inputFor` from open orders; verify `TestGoldenReplay`, `TestGoldenSweep`, and `opposite_fill_test.go` pass unchanged.
- [x] 1.4 Compute reserved buy notional once in `BacktestRiskGuard.CheckOrder`; verify admission decisions with the golden replay and parity suite (`RUNTIME_TEST_DSN=... cd engine && make parity`).
- [x] 1.5 Re-run the benchmark and record allocs, time, and peak-heap deltas in `design.md`; verify `cd engine && make test` passes.

## 2. Phase 2 - Replay peak memory (issue #55)

- [x] 2.1 Add a near-cap replay profile (200k synthetic candles, frequent fills/replacements) that reports allocations and heap, and run a near-cap executable under `/usr/bin/time -v` for cold and warm caches; verify an attribution table for candles, equity, and fills, an explicit pass/fail comparison of measured peak retained candle memory against the 512 MB container budget, and a written go/no-go on paging and the equity path in `design.md` before 2.4 starts.
- [x] 2.2 Move fetch-and-persist into a helper so the fetched candle slice is not kept live across reload, and chunk the cold-cache persist batch; verify the cold-cache near-cap RSS run shows no doubled candle peak (persist phase 343.5 MB → 103.9 MB, overall median 355.3 MB) and the golden replay still passes.
- [x] 2.3 Compute drawdown incrementally during replay and pass the summary to `CalculateMetrics`; verify `TestDownsampleMatchesPHPIndices`, `TestDownsampleKeepsSmallSeries`, golden replay, and a new test covering empty and single-point equity.
- [x] 2.4 Not applicable: the 2.1 profile did not select paging (all modes were below 512 MB and retained candles were only ~66 MB), so no `CandleSource` page iterator was added.
- [x] 2.5 Not applicable: paging was not selected by the 2.1 profile. Recoverable empty-cache and gap behavior stays in `loadOrFetchCandles`/`fetchPersistReload`, covered by the existing fetch tests.
- [x] 2.6 No equity compaction per the 2.1 profile (the stored curve is already downsampled to 1,000 points and post-replay heap is 33.5 MB); full-range and early-exit golden fixtures keep byte-identical equity strings and sample positions.
- [x] 2.7 Update `docs/backtesting.md` (fetch recovery and chunked cache writes) and `docs/engine.md` (replay memory) to match the implementation; verify the documented commands run as written, record median near-cap RSS and duration over three runs with a shared generator (including the `helper` mode), scheduler due-read p95 under concurrent replay, and the measured 512 MB budget result in `design.md`.
- [x] 2.8 Run the full engine gate and parity suite with Postgres enabled; verify `cd engine && make test` and `RUNTIME_TEST_DSN=... make parity` pass.

## 3. Phase 3 - Idle scheduler reads (issue #54)

- [x] 3.1 Extract the per-second scheduler sequence into `schedulerPass` and add idle and mixed-activity benchmarks using the existing `benchTracer`; verify with `cd engine && RUNTIME_TEST_DSN="$RUNTIME_TEST_DSN" DOCKER_NETWORK=trading-bot_default make bench` (DSN from the Compose `.env`) that the output contains the `BenchmarkScheduler…` result with `statements/op`, the benchmark is not skipped, and the zero-bot baseline is recorded per pass and per minute in `design.md`.
- [x] 3.2 Add `ReconcileSnapshot` and `DispatchSnapshot` plus a `SchedulerSnapshotStore` implemented by `*postgres.Store` (one pre-reconcile read for reconcile candidates; one post-reconcile read for stopped bots with orders, running bots with intervals, due bots, live bot ids, and feed symbols), and wire `RunScheduler` to them with the existing per-concern reads as the fallback; verify fake-store tests still pass and the Postgres integration suite produces identical decisions.
- [x] 3.3 Serve feed symbols from the latest post-reconcile snapshot with a direct-query fallback before the first pass; verify market-data subscription tests and that the 2s refresh issues no extra statement.
- [x] 3.4 Verify scheduling behavior under consolidated reads: interval edits, reconcile before dispatch with same-pass visibility, restart grace, stale pause, pending cleanup, cancellation retries for stopped bots, and paused/stopped live discovery; run `tick_interval_integration_test.go`, `reconcile_integration_test.go`, and `live_integration_test.go`.
- [x] 3.5 Add a Postgres-backed test using the pgx tracer that asserts an idle pass issues exactly the two scheduler-input reads; verify it runs with `RUNTIME_TEST_DSN` set, then record before/after statements per pass and per minute, query time, p95 two-read latency as the tick-start proxy (the full tick goroutine is out of scope), and EXPLAIN output showing the predicates are indexable in `design.md`.
- [x] 3.6 Document the two-read scheduler budget and its one-pass symbol freshness bound in `docs/runtime.md`; verify the documentation matches the implemented cadence and `cd engine && make test` passes.

## 4. Integration

- [x] 4.1 Run the full engine suite, parity suite, and the Laravel PHP suite; verify `cd engine && make test`, `RUNTIME_TEST_DSN=... make parity`, and the AGENTS.md `composer test` command all pass with live trading disabled.
- [x] 4.2 Confirm the three phases did not change golden fixtures (`git diff --exit-code tests/golden/engine`) and summarize the final before/after tables in `design.md`.

## Workflow follow-up

- Request review of the completed change before merging.
- Archive the change after review and verification.
