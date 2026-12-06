# Design

## Context

See `proposal.md` for the incident and motivation. The relevant current pieces:

- `engine/internal/plan` is the single evaluator used by preview, create, and update. It already emits `plan.center_price_band` when `|center - market| / market > 0.5` with no upper bound; Laravel forwards only `plan.errors()` to the validator.
- `PreviewBotRequest` resolves market data with `MarketDataResolver::resolve()`, while `StoreBotRequest` and `UpdateBotRequest` read `cached()` only, so a save without a warm cache has no market price for any check.
- `engine/internal/runtime` places the ladder from strategy intents, and `pause()` writes status, cause, and cancellation but passes `nil` context to activity and risk events. Pause causes are a fixed Go set and are also enforced by the `bots_pause_reason_check` database constraint created by `2026_11_27_000100_add_pause_provenance_to_bots_table.php`, whose list does not include `grid_off_market`.
- The paper matcher (`execution.Match`) fills crossed resting orders at the better of limit and observed price; that behavior stays.
- `ActivityRecorder::ENGINE_TYPES` is the allowlist for activity types written by the engine.
- `strategy-engine` currently says the Simple and Dynamic strategies place a limit order at every armed level; that wording has to move to intents.

## Goals / Non-Goals

**Goals:**

- Block a price-scale mistake at save whenever market data is obtainable, and refuse to start an off-scale ladder at runtime.
- Keep one source of truth for the threshold and the crossed-intent predicate so preview, paper, live, and replay cannot disagree.
- Make every skip and pause observable without flooding the insert-only activity log.

**Non-Goals:**

- Re-centering or auto-correcting a bot's stored center price.
- Re-checking every tick; legitimate drift after initialization is unchanged.
- Changing the paper/replay matcher for orders that were valid when placed.
- Replacing the 50% advisory band; it remains a warning below the off-scale threshold.
- Adding a UI-only check; the server and engine remain authoritative.
- Correcting the historical analytics of the deleted incident bot.

## Decisions

### One shared off-scale ratio of 10x

`engine/internal/gridguard` owns the ratio rule: a center is off scale when `max(center/market, market/center) >= 10`. `plan` and `runtime` both call it.

- Why 10x: decimal-place and quote-asset mistakes move a price by powers of ten (10x, 100x, 1e6x). 10x catches a one-decimal slip with headroom while leaving genuine drift up to 10x alone.
- Alternatives: 2x or 5x rejects long-lived grids edited after a rally; 100x misses a one-decimal typo. A per-deployment knob adds configuration with no demonstrated need; `gridguard` is the one place to change later.
- Arithmetic stays in the Go `decimal` package; no floats.

### Save-time enforcement belongs in the engine plan

`plan.Evaluate` emits a blocking `plan.center_price_scale` error on `center_price` and suppresses `plan.center_price_band` for the same setup, so an off-scale center yields exactly one error and no advisory. Laravel already forwards plan errors, so preview, create, and update reject without duplicated comparison logic.

Market data: `StoreBotRequest` and `UpdateBotRequest` keep their non-blocking `cached()` path for the ordinary plan evaluation. When the submitted center is being set or changed and the cache is cold, they resolve market data once for this check, accepting one public exchange call; a failed fetch skips the check and the runtime guard remains authoritative. This closes the API/scripted-save bypass without making every save depend on the exchange.

Update exemption: `UpdateBotRequest` compares the submitted center with the bot's stored strategy configuration. Only when they are equal does it drop `plan.center_price_scale` so name, fee, and interval edits of a stale-center bot are not blocked. The edit preview applies the same comparison and returns the condition as the non-blocking `plan.center_price_band` advisory, so the operator still sees the warning. Exit and risk edits use separate endpoints that never run the plan; they need no special case. A changed center is always enforced.

Source-backed creation derives the center from the run snapshot and is enforced like a manual setup, so a stale backtest cannot provision a broken live bot.

### Runtime guard on start/resume and before a reset rebuild

Two insertion points share one helper:

1. On every start or resume path that carries an initialized ladder — the `applyStatus` start command, the `applyDesired` desired-status reconciler branch, and the startup stale-tick auto-resume — compare the **active grid's current center** (falling back to the configured center when no grid row exists) with `bots.settings.mark_price`. Use the active grid center so a trailing grid that legitimately recentered is not compared with its original config center. Skip this check when persisted strategy state is uninitialized; the first-ladder guard handles a reset rebuild with the tick price. Skip it when the stored mark is missing or older than the effective stale threshold; a long stop can move the market more than 10x without indicating an error. The mark is timestamped separately in `settings.mark_price_at` because a start refreshes `last_successful_tick_at` without refreshing the mark. This catches the incident path without a private exchange call.
2. Before the first ladder placement whenever persisted state is uninitialized — a fresh bot or a strategy reset — compare the bot's current center with the tick's market price before state persistence, `syncGrid`, and `placeOrders`, so no grid or order rows are created on the pause path. This covers fresh bots, which have `settings = []` and therefore no stored mark for the start check.

Both call the existing `pause` path with the new `grid_off_market` cause. `pause` gains an optional metadata argument so `risk.grid_off_market` can carry `center_price`, `market_price`, and `ratio`; the alternative of calling `riskEvent` separately would duplicate the pause's risk plumbing.

Scope limit: a bot that is already running with an initialized ladder when this image deploys does not pass through start or reset, so it is not re-checked; crossing is handled per-intent by B3, and an operator can stop/start or reset it. The proposal and spec state this explicitly rather than implying a startup sweep.

### New database constraint must ship first

`grid_off_market` must be added to `bots_pause_reason_check` by a forward-only migration before an engine that writes it starts. Without it the pause write fails, the tick falls through to `tick_failure`, and the guard is non-functional. The migration drops and recreates the constraint with the existing values plus `grid_off_market`.

### Crossed-intent skip lives in placement, not matching

The runtime filters strategy intents immediately before `placeOrders`/`placeLiveOrders`: drop a buy with `limit >= market` or a sell with `limit <= market`. The filter is shared by paper and live, and replay applies the same predicate in its placement loop.

- One aggregated `order.crossed_level` activity per tick records the count and a few sample side/limit/market tuples, rather than one row per intent per tick, so a stuck ladder cannot flood the insert-only log. `order.crossed_level` is added to `ActivityRecorder::ENGINE_TYPES`.
- Why not pause: a single crossed level can appear from a normal fast move; the start/reset guard handles the systemic case.
- Why not let paper fill and skip live: that breaks parity.
- Why not change `Match`: resting orders must still fill through a gap; only new crossed placements are refused.

### Observability

- Plan errors appear under `center_price`; the advisory is suppressed for the same setup.
- The runtime guard writes one `risk.grid_off_market` risk event with center, market, and ratio, plus the `grid_off_market` pause cause.
- Crossed skips write one aggregated `order.crossed_level` activity per tick; the tick completion record gains a `crossed_intents` count.
- `docs/engine.md` lists the cause, guard, and counter; `docs/risk.md` lists the cause; `docs/bot-parameters.md` separates the error, advisory, and crossed placement.

## Risks / Trade-offs

- [A 10x band still permits a 2x-9x mistaken center, which mostly skips intents instead of filling] -> the aggregated warning and tick count make the stuck ladder visible; operators can edit the center and the risk layer still bounds notional.
- [Skipping crossed intents can miss a legitimate first-ladder gap fill] -> deliberate: a ladder should rest, and the previous behavior turned the whole near side into taker orders at one price. Resting orders placed earlier still fill through gaps.
- [The save-time check may make one blocking public market-data call when the cache is cold] -> bounded by the exchange client timeout; a failure skips the check rather than blocking the save, and the runtime guard still runs.
- [An already-running initialized bot is not re-checked after deploy] -> stated scope limit; B3 prevents new crossed placements and a stop/start or reset applies the guard.
- [A stale-center bot edited for an unrelated reason bypasses the save-time error] -> the runtime guard refuses its next start/reset and the advisory remains visible.
- [The new pause cause spans Go, the migration, docs, and tests] -> `pauseCause.valid()` and `bots_pause_reason_check` are both updated; a migration test and a pause-provenance test cover them.
- [Crossed skip changes replay results and breaks an existing advisory test] -> fixtures and the `BotCreationTest` off-scale expectation are updated deliberately; a separate >50%/<10x case keeps the advisory covered.

## Migration Plan

1. Add `gridguard`, the plan error and advisory suppression, the runtime guard, the pause metadata, and the crossed-intent skip with tests; update replay/parity fixtures and the existing advisory test.
2. Add the forward-only `bots_pause_reason_check` migration with `grid_off_market`.
3. Update `docs/bot-parameters.md`, `docs/engine.md`, and `docs/risk.md`.
4. Deploy order: deploy the app image with `RUN_MIGRATIONS=true` and wait for the migration and health, then deploy the engine image. When Compose starts both together, run `migrate --force` first or gate the engine on app health; the engine that writes `grid_off_market` must not start before the constraint accepts it.
5. Rollback is image-only except that the constraint keeps the extra value; it is harmless to older engines. Bots paused with `grid_off_market` stay paused because an older engine treats the unknown cause as ineligible for auto-resume.
