# Design

## Context

See `proposal.md` for the incident and required behavior. The current live path has two independent price spaces:

- Strategy and grid levels use plan precision calculated at decimal scale 16.
- Live placement rounds order prices to the venue tick before persisting `orders.price`.

Live fill reconciliation currently loads `orders.price` as the fill's level-identity price. `ApplyFillToLevelState` therefore writes venue-rounded disarm keys while `pair` is stored at plan precision. `LevelIsArmed` checks plan-precision strings, and paired re-arming compares a plan-precision `pair` with a venue-rounded fill price. Both direct disarm matching and paired re-arming break only for live fills; paper persists unrounded plan prices.

Separately, live sell placement caps quantity to available base. A capped positive quantity below `min_amount` or `min_notional` currently enters the same invalid-order aggregation as genuinely invalid intents, producing a critical `risk.invalid_order` event every cooldown window.

## Goals / Non-Goals

**Goals:**

- Make plan-level price the single identity for grid disarm bookkeeping.
- Normalize legacy venue-rounded disarm entries automatically and fail-safe.
- Classify capped dust-sell skips as expected deferrals with throttled warning activity.
- Keep live sell placement caps and no-order safety behavior unchanged.

**Non-Goals:**

- No change to order placement precision, submitted quantities, live safety gates, or exchange APIs.
- No change to paper fill behavior, grid level prices, or strategy level generation.
- No new risk-event type, database migration, or alert subscription.
- No change to operator-cancel disarming or ladder replacement rules.

## Decisions

### 1. Use plan-level price as the live fill's level identity

Live fill loading (`unappliedLiveFills`) already joins `grid_levels` to obtain the fill's grid level sequence. Select the joined grid level price as the identity price, falling back to the order price when the fill has no grid level. Pass that identity price through the shared execution-to-strategy fill adapter so `FillEvent.LevelPrice()` resolves to the plan-level price.

This keeps the strategy layer pure: strategies still compare prices without knowing venue tick rules. Disarm keys, paired prices, `LevelIsArmed`, `PruneDisarmedLevels`, and re-arm comparisons all remain in plan-price space. The execution fill price remains separate for PnL and `last_fill_price`.

Alternatives rejected:

- **Compare decimal values instead of strings.** Fixes formatting/trailing-zero drift only; a venue-rounded value such as `49573.47` is numerically different from plan `49573.4742`.
- **Key disarm entries by grid level sequence.** Robust to price precision, but changes the persisted state schema for every strategy, complicates pruning/pairing, and still needs legacy migration. Plan prices are already unique per ladder.
- **Round plan prices to venue precision everywhere.** Couples pure strategies to exchange rules and changes paper parity.

### 2. Normalize legacy rounded disarm entries before the live tick evaluates

On the live tick, load the active grid levels and cached symbol rules before `applyLiveFills`/`decide`, then rewrite legacy `disarmed_levels` keys and non-empty `pair` values before pending fills are applied, disarmed levels are pruned, or the strategy is evaluated:

1. Build the set of canonical plan-level prices from the active grid's levels. If no active grid or levels exist, skip normalization.
2. Leave values that already equal a canonical plan-level price unchanged (idempotence).
3. For each other key/pair, compare its decimal value against `roundOrderValue(level.Price, rules.PriceStep, rules.PricePrecision)` for every active level.
4. If exactly one level matches, rewrite the value to that level's canonical price string. If more than one level matches a **key**, never pick one: write the entry under every matching level's canonical plan price (preserving `side` and the entry's pair) so every candidate level stays disarmed. If more than one level matches a **pair**, set the pair value to empty so neither a paired fill nor `PruneDisarmedLevels` can re-arm the original level; the entry stays disarmed until a ladder rebuild or strategy reset. If zero levels match, leave the value unchanged.
5. Preserve entry metadata (`side`). Leave malformed or unparseable entries unchanged.

Use the existing per-client cached exchange rules. If rules cannot be loaded, skip normalization for that tick and proceed with the unchanged state rather than failing trading; normal live placement has its own rules error handling. Capture the pre-normalization state for comparison and include normalization changes in the tick's persistence decision: persist the normalized state through the existing strategy-state persistence path when normalization changed it, even if no fill or strategy decision changed state, so subsequent ticks are idempotent. A write failure follows existing strategy persistence failure handling.

Alternative rejected: a one-time operator grid rebuild/reset. It would work for the known affected bot but leaves other persisted live bots with rounded keys and discards disarm pair knowledge for the rebuilt grid; automatic normalization preserves the state.

### 3. Track capped sells and aggregate deferrals separately

In live placement, track whether the available-base cap reduced an intent's quantity. When a sell intent whose quantity was reduced by the cap is positive but falls below `min_amount` or `min_notional`:

- Do not add it to the invalid-order `orderSkips` aggregation.
- Keep the existing pending-sell quantity alignment for a persisted pending row.
- Record the skip reason (`below_min_amount` or `below_min_notional`) in a separate per-placement deferral aggregation.

A sell that was already below venue minimums without being reduced by the cap remains an invalid order and continues to produce `risk.invalid_order`. A cap rounded to zero remains a silent deferral, matching insufficient-inventory behavior and avoiding warning noise when no base inventory exists. A cap rounding failure remains the existing `quantity_precision` invalid order.

### 4. Throttle capped-sell deferral warnings as activity

After the placement attempt, if deferrals were recorded, reserve a cooldown using the existing five-minute per-bot event cooldown map keyed by a distinct `order.sell_deferred` type. When allowed, write one warning `activity_logs` entry with:

- type `order.sell_deferred`
- aggregated `orders_deferred` count
- per-reason `reasons` breakdown

Using the risk-event cooldown helper keeps the deferral throttle independent from `risk.invalid_order`. Route the deferral write through an error-returning activity helper (the existing `Runtime.activity` swallows write errors); if it returns an error, release the `order.sell_deferred` cooldown reservation so a later attempt can record it. No `risk_event` row and no alert is created. Also add `order.sell_deferred` to `ActivityRecorder::ENGINE_TYPES` and the non-alerting list in `docs/alerts.md` so the engine-reserved activity catalog and boundary tests stay aligned.

Alternatives rejected: a critical risk event (the original noise), an unthrottled per-tick activity row (floods the insert-only activity log for a 10-second tick interval), or a new warning risk event (still fills the risk table for an expected condition).

## Risks / Trade-offs

- **[Rounded prices collide across two plan levels]** → normalization marks every matching plan-level price disarmed for an ambiguous key instead of guessing one, so no candidate level is silently re-armed; an ambiguous pair is cleared so neither a paired fill nor pruning/recentering re-arms against a guess. Placement's existing rounded-price deduplication is unchanged.
- **[Rules lookup fails during normalization]** → legacy entries are left unchanged for that tick and the normal placement path's rules failure handling applies; no state is lost or silently re-armed.
- **[Rollback to old engine]** → normalized plan-price keys remain compatible with old `LevelIsArmed` matching, and old engines write rounded keys again; a later forward deploy re-normalizes them. Active paired re-arm behavior returns to the old defect only while rolled back, with no schema migration to reverse.
- **[Activity write failure]** → cooldown is released to retry, so transient insert failures do not suppress the warning forever.
- **[Normalization state write on tick]** → only written when a legacy value actually changes, and only once because normalization is idempotent.

## Migration Plan

- No database schema migration is needed.
- Engine deploy reloads live bots and normalizes any legacy rounded disarm entries on their next live tick using the active grid and cached symbol rules.
- No manual rebuild or strategy reset is required for affected bots; keep the existing live deploy/canary flow and verification.
- Update deployment notes to record the automatic normalization behavior and rollback compatibility.
