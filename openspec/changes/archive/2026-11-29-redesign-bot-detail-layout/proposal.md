# Proposal

## Why

The bot detail page gives the grid ladder the widest monitoring space while live open orders sit below it, so the most actionable information is visually secondary. Quantities also render Eloquent decimal strings verbatim, producing values such as `0.010000000000000000` that add noise without adding precision.

Operators therefore scroll past a full ladder to cancel a working order, and padded quantities make the order and fill tables hard to scan. Nothing else depends on this page, so the cleanup is cheap now and only gets more entangled as the page grows.

## What Changes

- Re-layout the bot detail page around a compact portfolio-style hierarchy: slim identity/action header, flat KPI strip, open orders as the primary monitoring card, inventory in a narrow rail, recent fills beside a bounded grid ladder, and a settings band after the monitoring bands.
- Keep protective exits and risk limits in that settings band, above the collapsed backtest comparison.
- Collapse the backtest comparison into a native disclosure, closed by default, while keeping every metric and caveat. Fold that presentation change into the existing comparison requirements.
- Add `formatQuantity` to the shared money helpers: trim insignificant trailing zeroes only, never round, and preserve meaningful precision.
- Apply the quantity formatter only to the three bot-detail surfaces: base inventory, open-order quantities, and fill quantities.
- Preserve the existing 5-second polling, cancel, start/pause/stop, live confirmation, archive, protective-exit, backtest, and grid-activity behavior.
- Update the dashboard docs and the source-string tests that pin the bot detail composition.
- Run the existing JavaScript unit tests in CI so the quantity precision rule is guarded on every pull request.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `trading-dashboard`: add a bot detail composition requirement for the desktop and narrow-screen hierarchy, open orders ahead of the bounded ladder, empty states, and settings/comparison order; modify the backtest comparison requirements for the collapsed disclosure.
- `money-formatting`: add a quantity presentation requirement that removes insignificant trailing zeroes without rounding or losing precision.

## Impact

- `resources/js/Pages/Bots/Show.vue`
- `resources/js/Support/money.js`
- `resources/js/Support/money.test.js`
- `tests/Feature/BotDetailTest.php`
- `docs/dashboard.md`
- `.github/workflows/ci.yml`

No backend payload, route, database, configuration, or dependency changes. `PlanPreview.vue` and the grid-activity fill table keep their current raw quantities; applying the helper there is a follow-up.
