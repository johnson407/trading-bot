# Proposal

## Why

A bot trading `BNB/BTC` breaks across the application because several paths assume the quote asset is `USDT` and that every monetary value fits two decimal places. Prices around `0.008 BTC` collapse to `0.01`, tiny fees and profit collapse to `0.00`, the create form keeps a `50000`-centered BTC/USDT ladder, fees are labelled `USDT`, and account totals add BTC units to USDT units as if they were the same currency. The problem affects any non-USD-quoted pair, not only `BNB/BTC`.

## What Changes

- Add one canonical symbol contract in PHP, Go, and JavaScript that parses `BASE/QUOTE`, returns the quote asset, rejects malformed symbols instead of silently falling back to `USDT`, and normalizes trimming and casing at every request and form boundary.
- Make monetary and price formatting quote-aware and precision-aware. Prices use the market's price precision when known. Balances, fees, PnL, inventory, capital, and equity use the quote asset's amount precision, or the greater of amount and price precision when only price precision is known. A non-zero amount that would round to zero extends up to the 16-decimal storage precision. USD-like quotes keep two decimals, with non-zero dust below `0.01` shown as `<0.01` rather than `0.00`.
- Make the create flow re-anchor price-dependent defaults when the symbol changes: refresh market data, replace the stale center price, scale arithmetic spacing and trailing distances, keep geometric spacing fractions unchanged, and rederive order size so a BTC/USDT ladder is never submitted for another pair. The edit flow is unchanged because a bot's symbol is fixed after creation.
- Derive fill fee currency from the traded pair's quote asset in paper and live paths, including Binance responses that omit the `fills` array. Only quote-asset fees reduce quote inventory and realized PnL. Orders and fills are attributed to the pair through their bot; no order/fill symbol column is added.
- Stop summing values across different quote assets. Analytics persists one row per quote asset per capture, and the dashboard groups totals by quote asset, labels each group with its asset, and shows a mixed-quote state instead of one meaningless headline when more than one quote asset is present.
- Label per-bot risk surfaces with the bot's quote asset. The account-scope risk-limit form stays neutral and states that the numeric limit applies separately in each bot's quote asset; it does not display one asset label or convert between assets.
- Update the money-formatting, exchange-account-snapshot, bot-provisioning, exchange-connectivity, grid-trading, risk-controls, analytics, and trading-dashboard specs, plus the affected docs and fixtures.
- **BREAKING**: `formatMoney` and `formatSignedMoney` require an explicit `quote` option. There is no `USDT` default. Existing call sites must pass the value's quote asset and, where known, its amount or price precision. Any test or snapshot asserting two decimals for crypto-quoted amounts will change.

## Capabilities

### New Capabilities

- `market-symbols`: canonical `BASE/QUOTE` parsing, validation, quote-asset derivation, venue symbol conversion, and the rule that no component invents a quote asset such as `USDT`.

### Modified Capabilities

- `money-formatting`: monetary and price presentation becomes quote-aware and precision-aware instead of always two decimals.
- `bot-provisioning`: changing the symbol invalidates and re-anchors price-dependent setup defaults and market metadata on create.
- `exchange-connectivity`: simulated and live fill fees carry the pair's quote asset.
- `exchange-account-snapshot`: live capital prefill displays the quote balance at that asset's amount precision.
- `grid-trading`: quote-asset fees reduce quote inventory; inventory remains denominated in the bot's quote asset.
- `risk-controls`: position and daily-loss limits are explicitly quote-denominated, per-bot surfaces label the bot's quote asset, and the account form stays neutral.
- `analytics`: equity snapshots and history keep quote assets separate instead of summing mixed units.
- `trading-dashboard`: equity, PnL, inventory, and risk values are grouped and labelled by quote asset.

## Impact

- PHP: `app/Domain/Support` (`Symbol`, `ParsedSymbol`), `app/Domain/Exchange`, `app/Domain/Portfolio`, `app/Domain/Risk`, `app/Domain/Analytics`, `app/Services/Exchange`, `app/Http/Requests` (symbol normalization before validation), bot and dashboard controllers, and the equity-snapshot schema.
- Go: `engine/internal/symbol`, `engine/internal/plan`, `engine/internal/runtime`, `engine/internal/backtest`, `engine/internal/exchange`, `engine/internal/store/postgres`, and shared symbol utilities.
- Frontend: `resources/js/Support/symbol.js`, `money.js`, `plan.js`, `accountSnapshot.js`, `botSetup.js`, `gridActivity.js`, the bot create/show/edit pages, dashboard, risk-limit form, and all backtest and sweep views.
- Data: equity snapshots gain a nullable `quote_asset` and one row per quote asset per capture; existing snapshots remain legacy with no backfill. Orders and fills resolve the symbol through their bot.
- Docs and fixtures: `docs/dashboard.md`, `docs/exchanges.md`, `docs/risk.md`, `docs/bot-parameters.md`, `docs/live-trading.md`, `docs/analytics.md`, BTC/USDT-only factories and tests, and the OpenSpec specs listed above.
- No live-trading gate, confirmation, or credential behavior changes. `TRADING_LIVE_ENABLED` stays false in all non-drill environments.
