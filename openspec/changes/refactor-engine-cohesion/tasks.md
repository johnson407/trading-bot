# Tasks

## Phase 0 — Baseline and guardrails

- [x] 0.1 Add a `bench` target to `engine/Makefile` and benchmarks for one paper tick, fill matching, ladder construction, one backtest candle loop, a ten-order cancel (credential-load and client-construction counters), tick SQL statement count, market-data frame decode, decimal arithmetic, and backtest candle inserts; record the baseline numbers and commit hash in `engine/BENCHMARKS.md`. Verify with `make -C engine bench`.
- [x] 0.2 Record the Phase 0 baseline: run `make -C engine fmt`, `make -C engine vet`, and `make -C engine test`; save the passing output and the list of golden files in the change notes. Verify the golden suite passes before any deletion.
- [x] 0.3 List the parity cases (admission boundary including resting-buy fees, risk pause, fill cross/gap/no-cross, grid keep/replace/shared-level, buy-then-sell accounting, strategy resolution) in `tests/golden/engine/parity_scenarios.md`. Verify each case names its inputs and expected decision.
- [x] 0.4 Add a `parity` target that requires `RUNTIME_TEST_DSN` and fails when it is absent. Add a CI job that provisions a disposable PostgreSQL service, exports `RUNTIME_TEST_DSN`, and then runs `make -C engine parity`; add `.github/workflows/ci.yml` to the impact list. The core kernel and fake-venue cases still run without a DSN under `go test`. Verify `make -C engine parity` passes with a DSN and fails without one.

## Phase 1 — Excise dead code

- [x] 1.1 Delete `engine/internal/tick`, remove `Runtime.Source` and the `tick` import, and rewrite `runtime_integration_test.go` and `tick_interval_integration_test.go` against `dueBotIDs`/SQL; update `docs/engine.md`. Verify `grep -rn "internal/tick" engine` returns nothing and `make -C engine build` and `make -C engine test` pass.
- [x] 1.2 Delete the `engine/internal/grid` implementations and replace the three live identifiers (`GridLevel`, `Side`, `LevelIdle`) with local runtime types; verify `grep -rn "internal/grid" engine` returns nothing and the suite passes.
- [x] 1.3 Trim `engine/internal/risk` to `ExitRules`: move `trimmedOptional` into `exitguard.go`, split `golden_test.go` so `TestExitRulesGolden` survives, delete the unwired guards, store, `risk.Bot`/limit/decision types, and their tests, and delete `Runtime.riskBot` plus the `risk` import in `runtime/bot.go` in the same task. Verify `grep -rn "NewRiskGuard\|NewDailyLossMonitor\|NewExitGuardMonitor\|NewLiveModeGuard\|NewConsecutiveFailureTracker\|risk.NewStore" engine` returns nothing and `make -C engine test` passes.
- [x] 1.4 Delete `backtest.NewStrategy` and route replay through `strategy.NewStrategy`; verify every key in the strategy fixture table resolves in both paths with `go test ./internal/backtest -run Strategy`.
- [x] 1.5 Remove `GetGridLevels` from the `Strategy` interface, keep ladder construction private to each strategy, and consume the existing `Decision.Levels`; keep `ShouldStop`, `Decision.Stop`, and `Decision.Events` because `strategy-engine` requires the stop decision and Martingale cap event. Replace the four `getGridLevels` golden cases with equivalent `initialize`/`onTick` level assertions (or a package-private test hook) and update `golden_test.go` and `strategies.json` in the same task. Verify `make -C engine test` and the strategy fixture suite pass.
- [x] 1.6 Delete unused runtime and exchange helpers (`runtime.fixed`, `parseOptional`, `boolPointer`, `exchange.Backoff`, `DefaultBackoff`, `Do`, `IsRetryable`) and `TestBackoffWaitsBeforeRetryingRateLimits`; verify `make -C engine build` and `make -C engine test` pass.
- [x] 1.7 Update `AGENTS.md` (remove the `app/Strategies` mirroring requirement, describe the Go-only strategy catalog), `docs/engine.md` §§“PHP golden engine fixtures”/“Risk gates”, `docs/runtime.md` §Components, `docs/bot-parameters.md`, `docs/risk.md` §Fees (align with the modified live-fee rule), and stale “ports deleted PHP” comments. Verify `grep -rn "app/Strategies\|preview-only PHP strategies" AGENTS.md docs engine` returns only intentional historical references and `RiskDocsTest` passes.
- [x] 1.8 Phase 1 gate: run `make -C engine fmt`, `make -C engine vet`, `make -C engine test`, and `make -C engine build`; confirm the golden output diff is empty and `git diff --stat` contains only deletions plus the mechanical call-site/type replacements and doc corrections; no semantic diff.

## Phase 2 — Live I/O

- [x] 2.1 Create one `*http.Client` in `engine/main.go` with explicit transport limits and inject it through `exchange.Factory.HTTPClient`; verify a test asserts two `NewBinance` calls share the same transport pointer.
- [x] 2.2 Add `runtime.ClientCache` keyed by bot ID with a fingerprint over exchange, testnet, and the encrypted credential columns; route place, sync, balance, and cancel through it. Verify a rotation test builds a new client and a repeat call returns the cached one.
- [x] 2.3 Cache `exchange.Client.Rules` per symbol with a one-hour TTL and single-flight invalidation on client replacement; verify a test proves the second placement makes no rules request and a replaced client refetches.
- [x] 2.4 Update `docs/engine.md` with client reuse, credential-rotation invalidation, and the rules TTL; verify the documented behavior matches the tests.
- [x] 2.5 Phase 2 gate: run the live integration suite (`CCXT_TESTNET` still off) and the ten-order cancel benchmark from 0.1; confirm one credential load and one client construction per cancel batch.

## Phase 3 — Shared execution kernel

- [x] 3.1 Create `engine/internal/execution` with string-backed `Side` (`"buy"`/`"sell"`), `Order`, `Fill` (`FeeCurrency`, `QuoteFee`), and `Portfolio` (`Apply`, `Equity`, `Unrealized`); add unit tests for buy, sell, average entry, realized P&L, fees, equity, and unrealized P&L. Verify `go test ./internal/execution`.
- [x] 3.2 Move `ExitRules` into `execution`, update the runtime and backtest call sites, and delete `engine/internal/risk`; verify `grep -rn "internal/risk" engine` returns nothing and `TestExitRulesGolden` passes in its new location.
- [x] 3.3 Implement `Admit` for capital (fee-inclusive resting buys), position notional, and open-order limits, returning a stable reason; add table tests including the capital boundary. Verify `go test ./internal/execution -run Admit`.
- [x] 3.4 Implement `CheckRisk` for daily loss and protective exits using `execution.ExitRules`, returning pause or pause-and-cancel (never an admission rejection); add per-bot, account, reset, and protective-exit tests. Verify `go test ./internal/execution -run Risk`.
- [x] 3.5 Implement `Match` with the close/cross rule, better-of-limit-and-observed pricing, full remaining quantity, fee application, and a pluggable price path; add buy, sell, gap-through, no-cross, and fee tests. Verify `go test ./internal/execution -run Match`.
- [x] 3.6 Implement `Reconcile` for grid state versus desired ladder; add matching-ladder, cancel-all-on-replacement, shared-level re-place, and no-op tests. Verify `go test ./internal/execution -run Reconcile`.
- [x] 3.7 Route the paper tick through `execution.CheckRisk`, `Admit`, `Match`, `Reconcile`, and `Portfolio`; delete the inline admission, fill, grid, and inventory implementations, but preserve the fill-time guards that a sell fill may not exceed available base inventory and a buy fill may not exceed available quote inventory including fee. Add tests for both guards. Verify the existing paper integration tests pass and the golden diff contains only the documented fee-inclusive capital boundary cases.
- [x] 3.8 Route replay through the same kernel; delete the duplicate admission, order-book matcher, and replay portfolio copy, and re-express the replay daily-loss path through `CheckRisk` so `risk_pause` and order cancellation are preserved without writing bot, risk, or activity records; keep stop-loss, take-profit, and range exits on their existing terminal outcomes. Verify the golden diff matches the same reviewed capital-boundary cases as the paper path and contains no other decision change.
- [x] 3.9 Route the live shared decisions through `execution.Admit`, `Reconcile`, and `Portfolio`, preserving cancel-before-lock on grid replacement, idempotent client order IDs, and the existing fee-currency rule (only a quote-denominated fee changes quote inventory); add a fake-venue test that drives admission, a grid replacement, and a venue fill. Verify the existing live integration tests pass unchanged.
- [x] 3.10 Add the `execution.Fill` to `strategy.FillEvent` conversion used by runtime and backtest, and replace the `paperfill.Fill` use in `runtime/live.go` with `execution.Fill` (or keep `paperfill` as the live/paper fill type adapter). Verify `grep -rn "paperfill" engine` shows only the adapter, its tests, and `runtime/live.go`.
- [x] 3.11 Consolidate strategy resolution on one catalog/factory used by runtime and replay; add a test that every registered key is replayable and an unknown key is rejected in both modes. Verify `go test ./internal/strategy ./internal/backtest -run Resolution`.
- [x] 3.12 Move the parity case list into `engine/internal/execution/testdata/` and build the harness: kernel cases for admission, risk, fill, grid, accounting, and resolution, plus a fake-live-venue case that runs without a database. Add a committed negative fixture with a deliberately divergent expectation so CI (not a manual edit) proves divergence fails. Add the DB-backed paper-tick case behind `RUNTIME_TEST_DSN`; the parity target from 0.4 requires it. Verify `go test ./internal/execution -run Parity` passes without a DSN, `make -C engine parity` passes with one, and the negative fixture fails when its expectation is used.
- [x] 3.13 Update `docs/engine.md` with the shared admission/fill/grid/accounting semantics and the fee-inclusive capital rule, and correct the stale “Fills happen at the limit price” sentence in `docs/exchanges.md` to the better-of rule. Verify the documented rules match the tests and `ExchangeDocsTest` still passes.
- [x] 3.14 Phase 3 gate: run `make -C engine parity` (kernel, DB-backed paper tick, fake live venue), the golden suite with a reviewed diff, the live integration suite, and the tick-telemetry test; confirm one `bot tick completed` record per tick.

## Phase 4 — Persistence seam and command boundary

- [x] 4.1 Define `TickSnapshot`, `TickChange`, and `TickStore` (`LoadTick`/`CommitTick` with `botID int64`) in `engine/internal/runtime`; add an in-memory fake. Verify the store fake and its snapshot/commit contract unit tests pass; the no-database tick test is verified in 4.7 after `Ticker` is extracted.
- [x] 4.2 Implement the PostgreSQL `LoadTick` for bot, settings, strategy config, grid, open orders, risk limits, and account risk; add an integration test asserting one snapshot load returns the same data as the current separate reads.
- [x] 4.3 Implement `CommitTick` as one transaction for fills, order changes, grid create/replace and level state, strategy state, settings, daily-loss risk-limit baselines, bot timestamps, activity, and risk events, carrying idempotency keys. Verify a mid-commit failure test retries without duplicating fills, and a tick that creates a grid, rolls the daily-loss baseline, and records an activity row commits all three.
- [ ] 4.4 Replace the tick's repeated `loadBot`, `openOrders`, and `risk_limits` reads with the snapshot; verify the statement-count benchmark drops and all integration tests pass.
- [x] 4.5 Batch paper fills into the tick transaction and add the strategy dirty check (`nil` state means unchanged); verify a no-op tick writes no strategy row and a fill tick writes all fills once.
- [ ] 4.6 Define `RuntimeStore` for the scheduler due query, reconcile reads, and archive scoping; move that SQL out of `Runtime`. Verify the runtime package no longer contains those queries and the scheduler/reconcile/archive tests pass.
- [ ] 4.6b Define `CommandStore` for command status, pause, risk-event, and activity writes plus kill-switch and heartbeat reads; move that SQL out of `Runtime`. Verify the command, pause, and heartbeat tests pass and `Runtime` has no command-plane SQL.
- [ ] 4.7b Extract `LiveExecutor` from `Runtime` and move live placement, cancellation, sync, and live reconcile SQL behind `LiveStore`; inject the store, not the pool. Verify the live integration tests pass and the executor holds no pool.
- [ ] 4.7c Add a no-database fake live venue parity test that drives the extracted `LiveExecutor` through admission, grid replacement, and a venue fill; move the kernel-only `venue_accounting` case onto that path. Verify `go test ./internal/runtime -run Parity` passes without `RUNTIME_TEST_DSN`.
- [ ] 4.7 Extract `Ticker` from `Runtime` and keep scheduling, commands, reconcile, and heartbeat on `Runtime`; extract `LiveExecutor` before its store is injected. Verify `go test ./internal/runtime` and the tick-level fake tests.
- [ ] 4.8 Replace `context.WithValue` tick stats with an explicit `*TickStats`/`tickRun`; verify the telemetry test still sees one record with counters and correlation ID.
- [ ] 4.9 Make bot locks a `Runtime` field and remove entries on archive and shutdown; verify the archive test and a lock-map size assertion.
- [ ] 4.10 Decode and normalize a protocol envelope once at the consumer edge, including top-level versus payload `bot_id`; verify a command with only the payload ID validates and executes against the same bot.
- [ ] 4.11 Update `docs/engine.md` and `docs/runtime.md` with the snapshot/commit lifecycle, the store boundary (`TickStore`, `RuntimeStore`, `CommandStore`, `LiveStore`), and the normalized command path; verify the docs name the same interfaces as the code.
- [ ] 4.12 Phase 4 gate: run the fake-store tick test without PostgreSQL, the full engine suite, and the statement-count benchmark; confirm `grep -rn pgxpool engine/internal/execution engine/internal/runtime` returns nothing (`main` and the backtest store may keep their pools) and tick execution no longer holds a pool.

## Phase 5 — Remaining efficiency and config

- [ ] 5.1 Ensure each strategy builds its ladder once per call and memoizes it for that call (dynamic and martingale); remove any remaining internal ladder recomputation. Verify strategy fixture outputs equal the Phase 0 recorded outputs and the replacement scenario is unchanged.
- [ ] 5.2 Replace the string-keyed level index and nested geometric loop with a keyed index and iterative pricing; verify the ladder benchmark improves and golden outputs are unchanged.
- [ ] 5.3 Remove the unused `bookTicker` subscription and the fabricated `Bid=Ask=Last`; also remove the fields confirmed unread: `MarketSnapshot.Bid`, `Ask`, `Symbol`; `BotSnapshot.BotID`, `BaseInventory`, `QuoteInventory`, `AverageEntryPrice`, `RealizedPnL`, `CapitalAllocation`; and `FillEvent.ExchangeFillID` and `FillEvent.ClientOrderID`. Update `runtime/tick.go`, `backtest/engine.go`, `engine/internal/plan/plan.go`, `strategy/golden_test.go`, `plan_test.go`, and `docs/engine.md`. Verify no strategy or runtime reads bid/ask and the market-data, plan, and golden suites pass.
- [ ] 5.4 Decode each market-data frame once into a typed struct; verify the frame-decode benchmark improves and the feed tests pass.
- [ ] 5.5 Write REST fallback prices back to the cache, coalesce concurrent misses per symbol, and use the lighter ticker endpoint; verify a test proves one upstream request for concurrent misses and a cache hit on the next tick.
- [ ] 5.6 Replace the backtest order book's append-only scan with a live open-order index pruned on fill/cancel; verify the backtest benchmark improves and the golden outputs are unchanged.
- [ ] 5.7 Batch backtest candle inserts; verify the backfill benchmark improves and stored candles match the previous run.
- [ ] 5.8 Cache decimal powers of ten and avoid re-normalizing equal scales; verify the decimal benchmark improves and arithmetic tests pass.
- [ ] 5.9 Route duplicated configuration defaults and base URLs through `config`, updating `engine/main.go:newPublicREST` and `engine/internal/backtest/fetcher.go`; verify the config tests and confirm `grep -rn api.binance.com engine` returns only `engine/internal/exchange/binance.go:binanceProductionURL`.
- [ ] 5.10 Phase 5 gate: run all benchmarks against the Phase 0 baseline, the parity suite, and the golden suite; confirm no decision changed and record the deltas in `engine/BENCHMARKS.md`.

## Integration verification

- [ ] 6.1 Run `make -C engine fmt`, `make -C engine vet`, `make -C engine test`, `make -C engine parity`, and `make -C engine build`; all must pass.
- [ ] 6.2 Run the PHP suite with the documented `-e` overrides and confirm no PHP test changed or failed (including `ExchangeDocsTest`).
- [ ] 6.3 Run `openspec validate refactor-engine-cohesion --strict` and resolve every warning.
- [ ] 6.4 Review the final diff for live safety: confirm the live-enabled gate, credential check, balance check, confirmation string, kill switch, and auto-resume rules are untouched.
- [ ] 6.5 Grep the tree for deleted package names, stale `app/Strategies` references, and “ports deleted PHP” comments; confirm only intentional historical references remain.

## Workflow follow-up

- Review the completed change with the project's review requirements, then archive it.
- Verify the archived specs contain `execution-parity` and that no other main-spec requirement changed.
