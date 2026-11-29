# Proposal

## Why

The Go engine works, but its execution semantics are copied rather than shared. Order admission, daily-loss handling, fill matching, grid synchronization, and portfolio accounting each exist in two or three independent implementations across live, paper, and replay. The `runtime` package is a god object that owns 103 inline SQL statements, so tick behavior cannot be tested without PostgreSQL. Roughly 2,300 production LOC are dead, unreachable, or superseded by another copy of the same logic.

With live/backtest parity now a hard requirement and the fleet expected to stay small (at most ~5 bots), the dominant risk is maintenance drift: a fix applied to one execution path silently leaves the others wrong, and no test can see the divergence. This change single-sources execution semantics, gives the runtime a testable persistence boundary, and removes the duplicate copies before they diverge further.

Runtime behavior is preserved except for two documented items: capital reservation becomes fee-inclusive on resting buys, so a marginal order can now be rejected, and an unreported live exchange fee now falls back to the bot's configured rate instead of recording zero. The `strategy-engine` stop and cap-event contract is retained; only its unrequired internal ladder helper is removed.

## What Changes

Phased, deletion-first. Each phase is independently mergeable and verifiable.

- **Phase 1 — Excise dead and duplicate code (no runtime behavior change).**
  - Delete `internal/grid` implementations (`Generate`, `Sync`, `LevelsMatch`, `OrderQuantity`, `PercentToFraction`) and keep only the level/side types the runtime still uses.
  - Delete `internal/tick`; it is reachable only through the test-facing `Runtime.Source` adapter, not the production scheduler. Remove `Source` and rewrite the two integration tests that use it.
  - Delete the unwired `internal/risk` guards (`RiskGuard`, `DailyLossMonitor`, `ExitGuardMonitor`, `LiveModeGuard`, `ConsecutiveFailureTracker`, `Store`) and their golden tests, retaining `risk.ExitRules` and its golden test.
  - Delete `backtest.NewStrategy` in favour of `strategy.NewStrategy`.
  - Remove `GetGridLevels` from the `Strategy` interface, keep ladder construction private to each strategy, and consume the existing `Decision.Levels`; keep `ShouldStop`, `Decision.Stop`, and `Decision.Events` because `strategy-engine` still requires the stop decision and Martingale cap event.
  - Delete unused helpers, including `exchange.Backoff` and its test.
  - Keep the MAX adapter (explicitly retained; it stays behind the existing `AllowUnverifiedMAX` gate).
  - Correct `AGENTS.md`, `docs/engine.md`, `docs/runtime.md`, and stale comments that still describe deleted PHP strategies or live internal packages.

- **Phase 2 — Live-path I/O wins (behavior-preserving).**
  - Cache one live client per bot, invalidated by credential generation, instead of loading and decrypting credentials on every place/sync/cancel.
  - Inject one shared `*http.Client` through `exchange.Factory` so each client does not build a new transport and TLS pool.
  - Cache exchange rules per exchange/symbol with a TTL instead of downloading `exchangeInfo` before every placement batch.
  - Preserve per-order risk gating and the exact live safety confirmations.

- **Phase 3 — Shared execution kernel (behavior-preserving except the documented capital and live-fee fallback rules).**
  - One order-admission gate (capital, position notional, open-order cap) used by live, paper, and replay.
  - One pre-tick risk action (daily loss and protective exits) that pauses and cancels; it is not an order-level rejection.
  - One fill matcher used by paper and replay, filling at the better of the limit and the observed price. Live consumes venue-reported fills and applies the same accounting rules to the quote-equivalent fee it supplies.
  - One grid synchronizer used by live, paper, and replay, and one portfolio/inventory primitive used by all three.
  - One strategy factory and one strategy catalog shared with preview.
  - Parity fixtures drive paper, replay, and a fake live venue and assert identical decisions where the modes share a decision.

- **Phase 4 — Persistence seam and command boundary (behavior-preserving).**
  - A per-tick snapshot store (`LoadTick`/`CommitTick`) instead of per-table repositories, plus narrow runtime, command, and live stores for the due query, reconcile/archive scoping, command-plane writes, and live placement SQL.
  - One per-tick snapshot load instead of 3–5 re-reads of the same bot, orders, and risk limits.
  - A unit-of-work for tick writes, with batched fills and a dirty check before persisting strategy state.
  - `runtime` stops holding `*pgxpool.Pool`; `main` injects the store interfaces, and tick behavior is testable with in-memory fakes.
  - The protocol envelope is decoded and its `bot_id` normalized once at the consumer edge, so validation and execution target the same bot.

- **Phase 5 — Remaining efficiency and cohesion gains inside the new structure.**
  - Build the strategy ladder once per strategy call; replace the O(perSide²) geometric loop and linear duplicate-order scan.
  - Prune the backtest open-order index instead of scanning all orders ever placed; batch candle inserts.
  - Cache decimal powers and avoid string round-trips for repeatedly parsed state.
  - Stop paying for unused market data (or consume bid/ask); coalesce REST fallback and write results back to the price cache.
  - Route duplicated configuration defaults and base URLs through `config` and one Binance URL constant.

- **BREAKING (internal only):** removed packages, interface members, and snapshot fields listed above. No HTTP route, response shape, database schema, or configuration-key changes. The user-visible effects are the fee-inclusive capital reservation, the corrected paper fill documentation, and using the configured fee rate when a live venue omits the fee; live trading remains opt-in and gated.

## Capabilities

### New Capabilities

- `execution-parity`: requirements that paper and replay agree on order admission, fill matching, grid synchronization, portfolio accounting, and strategy resolution for identical inputs; that live shares admission, grid synchronization, and accounting rules; and that parity is verified by executable fixtures.

### Modified Capabilities

- `risk-controls`: the **Live fill fees** requirement keeps the configured-rate fallback and the deliberate rule that a fee in the base or a third asset is recorded with its currency but does not change quote inventory, realized profit and loss, or fees paid. The fallback is now implemented in the Go live path; the doc previously described a dead PHP resolver. No other `risk-controls` requirement changes. `bot-runtime`, `backtesting`, `strategy-engine`, `exchange-connectivity`, and `grid-trading` requirements continue to hold; this change removes duplicate implementations and makes the parity expectation explicit. The stop decision, cap event, close-only fill rule, and cancel-all-on-grid-replacement behavior are preserved.

## Impact

- **Code:** `engine/internal/runtime`, `engine/internal/backtest`, `engine/internal/strategy`, `engine/internal/grid` (removed), `engine/internal/tick` (removed), `engine/internal/risk` (trimmed/removed after `ExitRules` moves), `engine/internal/execution` (new), `engine/internal/store/postgres` (new), `engine/internal/exchange`, `engine/internal/marketdata`, `engine/internal/decimal`, `engine/internal/protocol`, `engine/internal/config`, `engine/main.go`, `engine/Makefile`, `.github/workflows/ci.yml`.
- **Tests:** `tests/golden/engine/`, new parity fixtures (including a DB-backed paper-tick case required by `make parity` and a fake-live case), new Go benchmarks, focused store-interface tests. The existing live integration tests remain the live safety baseline.
- **Docs:** `AGENTS.md`, `docs/engine.md`, `docs/runtime.md`, `docs/bot-parameters.md`, the stale fill-price sentence in `docs/exchanges.md`, and the `docs/risk.md` fee paragraph. `ExchangeDocsTest` does not assert the corrected fill sentence and `RiskDocsTest` asserts only risk config keys, so no PHP test changes; `docs/dashboard.md` is unchanged.
- **Ops:** no migration, no new required configuration, no change to queue/Horizon or backtest caps. Live credentials and safety gates are untouched. The `risk-controls` live-fee edit is spec and documentation alignment only.
- **Risk:** the live path must keep its current decisions. Mitigated by capturing golden and live-integration baselines before Phase 1 and re-running them after every phase; the capital alignment lands with the parity fixture that proves it. The parity harness is not kernel-only: it exercises the paper tick and a fake live venue so a pass-through bug cannot hide.
