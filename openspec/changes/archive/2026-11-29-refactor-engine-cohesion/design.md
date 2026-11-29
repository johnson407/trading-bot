# Design

See `proposal.md` for motivation and scope, and `specs/execution-parity/spec.md` for the behavioral contract. This document records the technical choices and the order in which they land.

## Context

The engine is a single Go module, `github.com/johnson407/trading-bot/engine`, with a `main.go` composition root and `internal/*` packages. Runtime execution lives in `internal/runtime` (4,201 LOC, 103 inline SQL statements), replay in `internal/backtest`, strategy evaluation in `internal/strategy`, and paper fill simulation in `internal/paperfill`. Three parallel implementations exist for order admission, daily loss, fill matching, grid synchronization, and portfolio accounting. `internal/grid` is dead, `internal/tick` is linked only through `Runtime.Source`, and most of `internal/risk` is constructed only by tests.

Constraints that shape the design:

- PostgreSQL schema and column names are shared with Laravel; no migration is in scope.
- The runtime's live path must keep its safety gates, per-order risk checks, idempotent client order IDs, and reconcile behavior.
- Tick telemetry (one `bot tick completed` record with counters and correlation ID), the no-DB early return for a matching grid, cancel-before-lock on live grid replacement, and archived-bot scoping are contract-tested.
- Live fills are venue-reported. They can carry fees in the base or a third asset, but the current accounting rule is that only a quote-denominated fee changes quote inventory. Live inventory starts from the bot's stored inventory, seeded from allocated capital and updated by reconciled fills; a separate venue-balance sync is not in scope.
- The fleet is small (≤5 bots), so the design optimizes for comprehension and testability, not throughput at scale.
- Go tooling runs only in Docker (`engine/Makefile`); fixtures live in the repo-root `tests/golden/engine` directory.

## Goals / Non-Goals

**Goals:**

- One implementation each of order admission, pre-tick risk action, fill matching, grid synchronization, portfolio accounting, and strategy resolution.
- A tick path that can be exercised with in-memory stores, without PostgreSQL or an exchange.
- Identical decisions between paper and replay for identical simulated inputs, and between live and a fake venue for the decisions live shares (admission, risk pause, grid reconciliation, accounting). Pinned by executable parity fixtures.
- Fewer database round trips per tick and fewer exchange round trips per live operation, as a consequence of the new boundaries.
- Remove dead code and stale documentation before building on top of it.

**Non-Goals:**

- No database migration, HTTP/API change, configuration-key change, or PHP change.
- No change to the live safety model, credential handling, kill switch, or auto-resume rules.
- No new exchange; MAX stays behind `AllowUnverifiedMAX` and is neither enabled nor deleted.
- No change to live fee-currency normalization; the current rule that only a quote-denominated fee changes quote inventory is preserved and recorded as the modified `risk-controls` requirement.
- No rewrite of strategy mathematics beyond eliminating repeated ladder construction.
- No micro-optimization that does not remove duplication or a round trip (the fleet is small).
- No move of the runtime to a different process model, queue, or scheduler.

## Decisions

### D1. Delete dead copies instead of wiring them

`internal/grid` is removed outright. `internal/tick` is removed along with `Runtime.Source`; the scheduler's due query is already the production path, and the two integration tests that use `Source` are rewritten against `dueBotIDs`/SQL.

The unwired `internal/risk` guards and store are removed. The shared kernel replaces them as the single implementation. Keeping them as "reference" is rejected: their golden tests currently pass while production uses different code, which is worse than no test.

`risk.ExitRules` is the only production-used piece of `internal/risk`. Phase 1 keeps it and deletes the rest; Phase 3 moves it to `execution` (protective exits are execution semantics) and deletes `internal/risk`. `TestExitRulesGolden` is split out and kept. The MAX adapter stays, unchanged and gated.

### D2. New `internal/execution` package for shared semantics

```go
package execution

type Side string

const (
    SideBuy  Side = "buy"
    SideSell Side = "sell"
)

type Order struct {
    ClientOrderID string
    Side          Side
    Price         decimal.Decimal
    Quantity      decimal.Decimal
    LevelSequence *int
}

type Fill struct {
    ClientOrderID string
    Side          Side
    Price         decimal.Decimal
    Quantity      decimal.Decimal
    Fee           decimal.Decimal
    FeeCurrency   string
    QuoteFee      decimal.Decimal // normalized quote-equivalent fee
    LevelSequence *int
}

type Portfolio struct {
    Base, Quote, AverageEntry, RealizedPnL, Fees decimal.Decimal
}

func (p *Portfolio) Apply(f Fill) error
func (p *Portfolio) Equity(mark decimal.Decimal) decimal.Decimal
func (p *Portfolio) Unrealized(mark decimal.Decimal) decimal.Decimal
```

- `Side` stays string-backed with `"buy"`/`"sell"` values so SQL inserts, persisted strategy JSON, and golden fixtures keep their current representation. No rune conversion, no data migration. `internal/strategy` aliases `type Side = execution.Side` so existing strategy constants and `FillEvent.Side` remain assignable without conversions.
- `Fill` carries both the venue fee and a normalized `QuoteFee`; `Apply` uses `QuoteFee` for quote accounting and `Fee`/`FeeCurrency` for reporting. Paper and replay set `QuoteFee = Fee`. The live adapter supplies the same quote-equivalent fee the current inventory path uses: only a quote-denominated fee changes quote inventory, while a fee in another asset is recorded on the fill and does not silently change the quote balance. This preserves current live accounting rather than introducing a new fee-conversion rule; the `risk-controls` delta records it.
- `Admission` owns capital, position-notional, and open-order checks: `Admit(candidate Candidate, state State, limits Limits) Verdict`. It never pauses or cancels.
- `CheckRisk` owns daily loss and protective exits: `CheckRisk(state State, limits Limits, mark decimal.Decimal) RiskDecision`, returning `RiskNone`, `RiskPause`, or `RiskPauseAndCancel`. Live and paper persist the pause and risk event and cancel open orders. Replay maps a daily-loss breach to its existing `risk_pause` outcome and a protective exit to its existing terminal stop-loss, take-profit, or range-exit outcome, cancelling simulated orders without writing records.
- `Match` owns the close/cross rule: `Match(orders []Order, path PricePath, feeRate decimal.Decimal) []Fill`. It fills at the better of the limit and the observed price, full remaining quantity. The price source is a parameter, so a paper tick and a replay candle use the same function. Live does not call `Match`.
- `Reconcile` owns the grid diff: `Reconcile(current GridState, desired []Level) Change`, where `Change` lists placements and cancellations. A matching ladder returns an empty change; a replacement cancels every open order from the replaced grid and re-places the new ladder, including shared prices, matching current runtime and replay behavior.
- `StrategyResolver` is a single factory/catalog. `strategy.NewStrategy` remains the implementation; `backtest.NewStrategy` is deleted.

`internal/strategy` keeps `FillEvent` as a distinct type, not an embedded `execution.Fill`, because strategies use pointer fields and strategy-only tags:

```go
type FillEvent struct {
    ExchangeFillID    string
    ClientOrderID     *string
    Side              execution.Side
    Price             decimal.Decimal
    OrderPrice        decimal.Decimal
    Quantity          decimal.Decimal
    Fee               decimal.Decimal
    GridLevelSequence *int
}

func (f FillEvent) LevelPrice() decimal.Decimal { ... }
```

A constructor converts an `execution.Fill` into this shape at the runtime/backtest boundary. This keeps `Positive`/`LevelPrice` behavior, the pointer-typed `GridLevelSequence` used by strategies, and the golden fixture builder unchanged during Phase 3. Phase 5 removes the unread `ExchangeFillID` and `ClientOrderID` fields and their writers. `internal/paperfill` becomes a thin adapter that supplies the tick price path to `execution.Match`; its `Fill` type is replaced at the live call site by `execution.Fill`.

Rationale: the package depends only on `decimal`, so runtime, backtest, and strategy can all import it without cycles. Alternatives considered: putting the kernel in `internal/runtime` (backtest would import runtime, which drags in pgx and the scheduler) and a shared `internal/domain` type package (an extra layer for little gain).

### D3. Unify capital reservation on the stricter, fee-inclusive rule

Live currently reserves `newNotional + newFee + openBuyNotional`; replay reserves fees on all committed buys. The kernel uses the stricter form:

```
newNotional + newFee + sum(openBuyNotional + openBuyFee) > freeQuote  => reject
```

This makes live and paper marginally more conservative, never less. Replay adopts the same rule. The parity fixture for the boundary case is written before the switch, and the expected golden outputs are reviewed rather than bulk-regenerated. This is the one intentional admission change in the change; it is called out in the proposal's risk section.

Alternative considered: adopt live's looser formula everywhere. Rejected because it makes replay optimistic and weakens a real-money guard.

### D4. One admission call site and one risk action per execution mode

- Live and paper both call `execution.Admit` immediately before persisting a paper fill or calling `PlaceLimit`.
- Replay calls the same function from its candle loop.
- Before admission, every mode calls `execution.CheckRisk`. A daily-loss or protective-exit breach pauses the bot and cancels open orders; it never becomes an `Admit` rejection. Live and paper persist the pause and risk event; replay maps the same decision to its `risk_pause` or terminal protective-exit outcome and cancels simulated orders without writing records.
- `risk.RiskGuard`, `risk.DailyLossMonitor`, the inline admission checks in `runtime/tick.go`, and the checks in `backtest/riskguard.go` are deleted once the kernel covers their cases. The replay daily-loss path is re-expressed through `CheckRisk`, not deleted.

The live-only gates (live-enabled flag, credential check, balance check, exact confirmation) stay in `runtime/live.go` and are not part of the kernel. `execution.Admit` never talks to an exchange.

### D5. Tick owns a snapshot; stores own SQL

`internal/runtime` stops holding `*pgxpool.Pool` for tick execution. A `Ticker` (new type in the runtime package, split from `Runtime`) depends on narrow consumer-side interfaces:

```go
type TickStore interface {
    LoadTick(ctx context.Context, botID int64) (TickSnapshot, error)
    CommitTick(ctx context.Context, botID int64, change TickChange) error
}

type RuntimeStore interface {
    DueBotIDs(ctx context.Context, now time.Time) ([]int64, error)
    ReconcileCandidates(ctx context.Context) ([]ReconcileCandidate, error)
    ArchiveScopedBot(ctx context.Context, botID int64) (bool, error)
}

type CommandStore interface {
    SetStatus(ctx context.Context, change StatusChange) error
    Pause(ctx context.Context, change PauseChange) error
    RecordRiskEvent(ctx context.Context, event RiskEvent) error
    RecordActivity(ctx context.Context, event ActivityEvent) error
    KillSwitch(ctx context.Context) (bool, error)
    Heartbeat(ctx context.Context) (Heartbeat, error)
}

type LiveStore interface {
    RecordPlacement(ctx context.Context, placement PlacementRecord) error
    RecordCancellation(ctx context.Context, cancellation CancelRecord) error
    LiveReconcileState(ctx context.Context, botID int64) (LiveReconcileState, error)
    RecordVenueFill(ctx context.Context, fill VenueFill) error
}

type TickSnapshot struct {
    Bot            Bot
    Settings       BotSettings
    StrategyConfig StrategyConfig
    Grid           *GridState
    OpenOrders     []Order
    RiskLimits     RiskLimits
    AccountRisk    AccountRisk
}

type TickChange struct {
    Fills          []execution.Fill
    Orders         []OrderChange
    Grid           *GridChange // create, replace, level state, or stop
    StrategyState  []byte      // nil means "unchanged"
    BotTimes       BotTimeChange
    Settings       *[]byte
    RiskLimits     []RiskLimitChange // day-start baselines and resets
    RiskEvents     []RiskEvent
    Activity       []ActivityEvent
}
```

- `LoadTick` is one read of the aggregates the tick needs. It replaces 3–5 `loadBot` calls, 3–5 open-order fetches, and 2–3 `risk_limits` reads.
- `CommitTick` is one transaction for the tick's writes. Paper fills, order status changes, grid creation/replacement and level state, strategy state, settings, daily-loss risk-limit baselines, bot timestamps, activity, and risk events commit together. Fill and order writes carry the existing idempotency keys so a retry after a failed commit is safe.
- A nil `StrategyState` is the dirty check that `persistStrategy` lacks today.
- Live HTTP placement cannot be inside the DB transaction; it stays outside, with the existing lookup-before-retry and reconcile logic. `CommitTick` records the resulting order rows afterwards.
- The `pgx` implementation lives in `internal/store/postgres` and is the only new place that imports `pgxpool`. `main.go` and the backtest store keep their pools; they are outside the tick path. The store imports the runtime package for the snapshot types, and `main` injects it as `TickStore`/`RuntimeStore`, so the runtime never imports the store implementation.
- The scheduler's due query, reconcile reads, and archive scoping move behind `RuntimeStore` methods so `Runtime` no longer writes SQL.
- The command plane's status, pause, risk-event, and activity writes and its kill-switch/heartbeat reads move behind `CommandStore`.
- Live placement, cancellation, sync, and live reconcile SQL move behind a `LiveStore` used by `LiveExecutor`; the executor receives the store, not the pool.
- After these moves, `internal/runtime` holds no `*pgxpool.Pool`; `main` owns the pool and injects the store interfaces.

Alternatives considered: a generic repository per table (too chatty and still allows N+1), and an ORM (new dependency, no benefit for hand-written SQL). A single per-tick snapshot matches the actual access pattern.

### D6. Split responsibilities inside the runtime package, not into many packages

`Runtime` keeps the command plane, scheduler, reconcile loop, and heartbeat. New types take over the rest:

- `Ticker` — one bot tick, from snapshot to commit.
- `PaperExecutor` — paper fill/order persistence through `TickStore` and `execution`.
- `LiveExecutor` — placement, sync, cancellation, live reconcile, and venue-fill normalization.
- `Telemetry` — the single tick-completion record.

`tickStats` moves from `context.WithValue` to an explicit `*TickStats` on the `Ticker`/`tickRun`. Helpers take the run as a parameter. The one-record-per-tick contract and correlation ID stay unchanged.

Package-level `botLocks` becomes a field on `Runtime`; entries are removed when a bot is archived or when the runtime shuts down.

### D7. Ladder is built once per strategy call

`Decision.Levels` already exists and every strategy populates it. The change is to remove `GetGridLevels` from the `Strategy` interface: `OnTick`/`OnFill` keep their ladder construction private and return the ladder they used, and the runtime consumes `Decision.Levels`. `ShouldStop`, `Decision.Stop`, and `Decision.Events` stay because `strategy-engine` still requires the stop decision and the Martingale cap event. They remain latent until a strategy sets them, which is existing behavior.

For grid replacement, the runtime keeps its current second `OnTick` evaluation; the existing backtesting scenario depends on that behavior and it is not part of this change. The win is that each evaluation builds its ladder once instead of once per `GetGridLevels` caller. Dynamic and martingale strategies memoize their ladder for the duration of one call. `BuildLevels` uses a keyed index instead of a string map plus `Price.String()` per level, and the geometric price is computed iteratively rather than with a nested loop.

Alternative considered: caching the ladder on the strategy instance across ticks. Rejected because it risks serving a stale ladder when configuration changes and complicates the stateless strategy contract.

### D8. Live client and exchange rules are cached

`runtime` gains a `ClientCache`:

```go
type ClientCache struct {
    mu      sync.Mutex
    entries map[int64]cachedClient // bot ID
}

type cachedClient struct {
    client      exchange.Client
    fingerprint string // exchange + testnet + hash(encrypted credential columns)
    rules       map[string]cachedRules
}
```

- The fingerprint invalidates the entry when credentials, exchange, or testnet mode change.
- One `*http.Client` is created in `main` and injected through `exchange.Factory.HTTPClient`, with explicit transport limits. `exchange.NewBinance` reuses it instead of building a transport per call.
- `Rules` is cached per symbol with a TTL (default one hour) and single-flight. It is invalidated with the client entry.

Alternatives considered: caching by credential hash only (cannot distinguish bots sharing a key and makes rotation ambiguous) and a global client per exchange (credentials are per bot).

### D9. Market data and backtest efficiency follow the boundaries

- `bookTicker` is either consumed by a real bid/ask field or no longer subscribed. Since no strategy reads bid/ask, Phase 5 removes the subscription and the fabricated `Bid=Ask=Last`, and updates `docs/engine.md`.
- Frames are decoded once into a typed struct; the inner `map[string]any` pass is removed.
- REST fallback writes its result back to the price cache and coalesces concurrent misses for the same symbol. The lighter ticker endpoint is used where it carries the needed price.
- `SimulatedOrderBook` keeps a live index of open orders keyed by price and sequence, and removes entries on fill/cancel. History needed for metrics stays in the existing fills list. Candle inserts are batched.
- `decimal` caches powers of ten and avoids re-normalizing values whose scales already match.

These are Phase 5 because Phases 3–4 rewrite the call sites.

### D10. Configuration defaults have one source

`config` exposes the defaults; `main` and `internal/backtest/fetcher.go` call it instead of duplicating literals. One constant holds the Binance base URL. Environment variable names and precedence are unchanged.

### D11. Protocol decoding is normalized at the edge

The consumer decodes an envelope once into a typed command, normalizes `bot_id` from payload or top level, and passes the command to the runtime. Runtime methods take typed commands, not `protocol.Envelope`. Validation and execution therefore agree on which bot a command targets.

This is deferred to Phase 4 because the command plane shares the store boundary; it is not required for parity.

## Risks / Trade-offs

- **Live behavior drifts during extraction** → Phase 0 records golden outputs and a live-path integration baseline; every phase reruns them; the admission switch lands with its parity fixture.
- **The kernel becomes a new god package** → it owns only pure decisions over values; I/O, scheduling, and persistence stay outside. Package review checks that `execution` imports only `decimal` (and Go's standard library).
- **One transaction per tick changes partial-failure behavior** → idempotency keys on fills and order changes; a failed commit is retried from the snapshot; tests cover a mid-commit failure.
- **Ladder reuse changes dynamic/martingale behavior** → `Decision.Levels` must equal the old `GetGridLevels` output; fixture tests compare both during the transition, then the old method is removed. The second replacement evaluation is kept.
- **Removing "dead" fields breaks persisted JSON** → fields are verified unread before removal; decoding ignores unknown keys, and no migration is required. Run the full golden suite after each deletion batch. Fields still written by the tick are removed in Phase 5 with their writers, not in Phase 1.
- **Cached client serves rotated credentials** → fingerprint covers the encrypted credential columns and exchange/testnet; a rotation test asserts a new client is built.
- **Rules cache serves stale filters after a venue change** → TTL plus invalidation on client replacement; a rules refresh failure falls back to a fresh fetch, not a stale accept.
- **Backtest golden files change at the capital boundary** → review the diff explicitly; do not bulk-regenerate. The acceptance gate is "only the documented boundary cases changed".
- **Kernel-only parity could miss a pass-through bug** → the harness includes a fake live venue that runs without a database and a DB-backed paper-tick case required by `make parity`; kernel tests alone do not satisfy the gate.
- **Live fee-currency handling is lost in the shared portfolio** → `Fill` carries `FeeCurrency` and `QuoteFee`, and the live adapter keeps the current rule that only a quote-denominated fee changes quote inventory; a live exchange-fee test must pass before the live accounting path is switched.
- **The worktree's `AGENTS.md` is stale** → Phase 1 corrects the `app/Strategies` paragraph and the mirroring instructions in the same commit as the deletions.

## Migration Plan

No schema or configuration migration. Each phase is a separate mergeable change on the worktree branch; the engine binary is rebuilt and deployed only after the phase gate passes.

- **Phase 0 — Baseline.** Add `make bench` (tick, fill matching, ladder build, backtest candle loop, ten-order cancel, tick statement count, frame decode, decimal arithmetic, candle inserts) and capture baseline numbers. Snapshot current golden outputs and the parity scenarios. No production change.
- **Phase 1 — Deletion.** Remove `internal/grid`, `internal/tick` plus `Runtime.Source`, unwired `internal/risk`, the duplicate factory, dead interface members, and unused helpers; fix `AGENTS.md` and stale docs. Gate: `make fmt`, `make vet`, `make test`, full golden suite, `go build ./...`; grep proves no remaining references, with only mechanical call-site edits in the diff.
- **Phase 2 — Live I/O.** Shared HTTP client, per-bot client cache, rules cache. Gate: live integration tests (fake venue), credential-rotation test, cancel/place round-trip counts from the Phase 0 benchmark.
- **Phase 3 — Kernel.** Introduce `execution`, route paper, replay, and the live shared decisions through it, delete the duplicate admission/risk/fill/grid/portfolio code, add parity fixtures. Gate: `make parity` green (including the DB-backed paper tick and fake live venue); golden outputs unchanged except the documented capital boundary; tick telemetry unchanged; live integration tests unchanged.
- **Phase 4 — Persistence and command boundary.** Introduce `TickStore`/`TickChange`, `RuntimeStore`, `CommandStore`, and `LiveStore`, move SQL behind store methods, split `Ticker` from `Runtime`, make `tickStats` explicit, normalize protocol commands. Gate: store fake tests run without PostgreSQL; existing integration tests pass; statement-count benchmark drops; the runtime package no longer imports `pgxpool`.
- **Phase 5 — Efficiency and config.** Market-data cleanup, unused field removal, backtest index pruning, decimal cache, ladder single-build, config defaults. Gate: benchmarks show the expected direction; no parity or golden decision change.

Rollback is a revert of the current phase; phases never require a data rollback. If Phase 3's capital alignment proves contentious, it can be split into its own commit and reverted independently while keeping the kernel.

## Open Questions

- Whether MAX becomes a supported live venue; the adapter and gate stay as they are, so this does not affect the plan.
- Whether a future strategy needs bid/ask; if so, the `bookTicker` subscription is retained and wired rather than removed in Phase 5.
- The exact rules-cache TTL (one hour is the working default); it is a constant, not a configuration key.
