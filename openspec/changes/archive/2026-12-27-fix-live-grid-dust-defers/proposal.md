# Proposal

## Why

A live `simple-grid` bot emits a recurring critical `risk.invalid_order` event while behaving correctly: leftover base inventory below the venue minimum notional is capped into a dust sell that is skipped, and a filled grid level is retried because its disarmed entry was recorded at the venue-rounded order price while grid levels use plan precision. This hides genuine invalid orders in noise and can cause a live bot to re-enter a level that should stay disarmed until its paired level fills.

## What Changes

- Treat a positive live sell that is capped below the venue minimum amount or notional as an expected deferral instead of an invalid order: no critical `risk.invalid_order` entry, while preserving the no-order safety cap and pending-sell quantity alignment. A cap that rounds to zero remains a silent deferral.
- Record the positive capped-sell deferral as an aggregated, throttled `order.sell_deferred` warning in the activity log so dust inventory remains observable without spamming critical risk events.
- Canonicalize grid disarm bookkeeping to plan-level prices so disarm keys, paired prices, arming checks, re-arming, and pruning all compare in the same price space regardless of venue price rounding.
- Automatically normalize legacy venue-rounded `disarmed_levels` keys and pairs on the live tick before pending fills, pruning, or strategy evaluation. An ambiguous legacy key records every matching plan level as disarmed so no candidate level is silently re-armed; an ambiguous pair is cleared so neither paired fills nor pruning can re-arm the level; unmatched entries are left unchanged.
- Add regression coverage for dust-capped live sells, capped-sell ordering constraints, rounded-price disarm/re-arm behavior, legacy normalization, and throttled deferral activity.
- Update the affected specifications, engine/risk/strategy docs, and deployment notes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `risk-controls`: Live sell quantity bounds gain expected-deferral classification and throttled warning activity for capped sells below venue minimums; invalid-order aggregation excludes expected capped-sell deferrals.
- `grid-trading`: Level re-arming after fills identifies levels by plan-level price independent of venue rounding, and normalizes legacy rounded disarm entries.

## Impact

- Go engine live placement and fill reconciliation (`engine/internal/runtime`, `engine/internal/strategy`).
- Strategy disarm state persisted in `strategy_configs.state` for live bots using grid-based strategies, including existing production bots with rounded keys.
- Activity log type `order.sell_deferred` and risk-event classification; add `order.sell_deferred` to `ActivityRecorder::ENGINE_TYPES` and the non-alerting list in `docs/alerts.md`. No new exchange endpoints and no live safety-gate changes; normalization reuses the cached symbol rules and skips when they cannot be loaded.
- Docs `docs/risk.md`, `docs/engine.md`, `docs/strategies.md`, `docs/alerts.md`, and release/deployment notes; relevant OpenSpec specs and tests.
