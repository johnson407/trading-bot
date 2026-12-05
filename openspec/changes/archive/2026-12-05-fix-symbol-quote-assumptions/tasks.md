# Tasks

## 1. Shared symbol contract

- [x] 1.1 Create a dedicated worktree from `main` and verify `git status` is clean before editing.
- [x] 1.2 Add `app/Domain/Support/Symbol.php` and `app/Domain/Support/ParsedSymbol.php` with normalize, parse, base, quote, and Binance/MAX venue helpers; add `tests/Unit/SymbolTest.php` covering lowercase/whitespace normalization, missing quote, extra separators, identical assets, and `BNB/BTC`; verify it passes.
- [x] 1.3 Add `engine/internal/symbol/symbol.go` with the same contract and table-driven tests covering `BNB/BTC`, `BTCUSDT`, invalid input, and venue conversion; verify with `go test ./internal/symbol/...`.
- [x] 1.4 Add `resources/js/Support/symbol.js` and `symbol.test.js`; verify `npm run test:js -- symbol` or the project's filtered JS test command passes.
- [x] 1.5 Replace `resources/js/Support/accountSnapshot.js`'s local `SYMBOL_PATTERN` and `quoteAsset` with imports from `symbol.js`, update `accountSnapshot.test.js`, and grep `resources/js` for other local `split('/')` or quote helpers.
- [x] 1.6 Replace PHP `?? 'USDT'` and `array_pad(..., 'USDT')` quote fallbacks in `LiveModeGuard`, `InventoryLedger`, `FeeResolver`, `CcxtExchangeClient`, `PaperExchangeClient`, and `GridPlanRequest` with `Symbol`; verify each affected feature test and add a malformed-symbol failure test.
- [x] 1.7 Replace Go `quoteAsset` fallbacks in `runtime/tick.go` and `backtest/engine.go`, and remove the empty-symbol `BTC/USDT` default in `backtest/configuration.go`; verify `go test ./internal/runtime/... ./internal/backtest/...` passes and a missing symbol is rejected.
- [x] 1.8 Normalize `symbol` by trimming and uppercasing before validation in `StoreBotRequest`, `PreviewBotRequest`, `BotController`, and `BacktestBotPrefill`, and normalize the create/edit form input; feature-test ` bnb/btc `, `BTC/BTC`, `BNB-BTC`, and `BNB/BTC/USDT`.
- [x] 1.9 Add a PHP feature test that creates and previews a `BNB/BTC` bot and asserts the persisted bot, plan request, order attribution through the bot, and validation errors use `BNB/BTC`; verify with `php artisan test --filter=Symbol`.
- [x] 1.10 Audit stored bots and backtest snapshots for empty symbols before removing defaults; backfill from the owning bot/run where possible, return an explicit error for the remainder, and add a legacy empty-symbol failure test.

## 2. Quote-aware monetary formatting

- [x] 2.1 Add `config/money.php` with `usd_like_quotes`, `max_fraction_digits` (16), and `default_price_fraction_digits` (8), share it through `HandleInertiaRequests`, and configure the JS formatter once in `app.js`; verify the shared prop appears in an Inertia feature test.
- [x] 2.2 Rewrite `resources/js/Support/money.js` so `formatMoney` and `formatSignedMoney` require `{ quote }` and accept `{ precision, precisionType }`; add tests for USDT two decimals, USD dust below `0.01` as `<0.01`, `0.00796500` BTC price precision, `0.000042` PnL, `0.0000008` fee, `0.00000001` fee, signed zero, large non-scientific values, unknown precision, and a missing quote failing.
- [x] 2.3 Update `resources/js/Support/plan.js` and `resources/js/Support/gridActivity.js` to pass quote, price precision, and amount precision and delegate price formatting to the shared formatter; verify their unit tests cover BTC prices and notionals.
- [x] 2.4 Update `resources/js/Support/accountSnapshot.js` live prefill to display at the quote asset's amount precision and add tests for `0.05` BTC free balance, `0.004923` BTC prefill, untouched raw submission, and the existing USDT `980.00` case.
- [x] 2.5 Add a JS/feature test that renders a `BNB/BTC` plan preview and asserts distinct level prices instead of repeated `0.01`; verify the test fails against the old two-decimal formatter.

## 3. Fee currency and inventory accounting

- [x] 3.1 Remove the `USDT` defaults from `ExchangeOrder` and `FillData`; make fee currency explicit and change `CcxtExchangeClient::mapOrder(array $order, ?string $requestedSymbol = null)` plus `mapFeeCurrency(array $order, string $canonicalSymbol)` so `order()` and `openOrders()` pass the bot symbol and a missing symbol fails closed; verify the exchange contract tests pass, including missing and venue-formatted symbols.
- [x] 3.2 Update `PaperExchangeClient` to record fees in the pair's quote asset and add a `BNB/BTC` paper fill test asserting a `BTC` fee; verify with `php artisan test --filter=PaperExchangeClientTest`.
- [x] 3.3 Pass the symbol into Go Binance and MAX order parsing so a response without `fills` records the quote asset; add parser tests for `BNB/BTC` with and without reported fee assets.
- [x] 3.4 Update the Go live inventory path so only quote-asset fees reduce quote inventory; add a `BNB/BTC` livestore test and verify `go test ./internal/runtime/... ./internal/exchange/...` passes.
- [x] 3.5 Add a paper BNB/BTC fill accounting test that asserts quote inventory, realized PnL, and fees paid use BTC; verify with the focused PHP or Go test.

## 4. Per-quote equity analytics

- [x] 4.1 Add the forward-only migration for nullable `equity_snapshots.quote_asset`, replace the old unique key with `(user_id, captured_at, quote_asset)`, add a partial unique index on `(user_id, captured_at) WHERE quote_asset IS NULL`, and add the quote-asset index; update the model and factory; verify `php artisan migrate`, a schema assertion test, and that a duplicate legacy null insert fails.
- [x] 4.2 Update `EquitySnapshotter` to group bots by quote asset and upsert one row per quote asset per `captured_at`; add tests for a single USDT account, a BNB/BTC account, a mixed account (two rows sharing a capture time), archived bots, and a malformed symbol being skipped.
- [x] 4.3 Update `EquityHistory` to return per-asset `series` with independent points, metrics, latest, and collecting flags, allowing series to have different latest capture times; add unit tests for one series, mixed series, single point, differing latest times, and legacy rows.
- [x] 4.4 Return `legacy_count` for pre-migration rows and add a test that legacy rows are excluded from every series and are never backfilled; update `docs/analytics.md` and verify its owning test if one exists.
- [x] 4.5 Update `DashboardController` to return PnL grouped by quote asset and add a feature test with a USDT bot and a BNB/BTC bot asserting two groups and no combined total.

## 5. Symbol-change re-anchoring on the bot form

- [x] 5.1 Add `reanchorForSymbol({ previousSymbol, nextSymbol, form, market, spacingType })` to `resources/js/Support/botSetup.js` and unit-test center replacement, arithmetic spacing scaling, geometric fraction preservation, order-quantity derivation, cleared fields when market data is missing, and no change when the symbol is unchanged.
- [x] 5.2 Wire the symbol watcher in `Bots/Create.vue` to fetch market data and apply `reanchorForSymbol`, skipping the initial mount and source-backed mode; verify with a JS unit test and a feature test that a stale `50000` center is not submitted for `BNB/BTC`.
- [x] 5.3 Fetch market data for the initial BTC/USDT pair on mount so the literal `50000` default is replaced by a current price before the first preview; when the fetch fails, clear price-dependent fields and keep `50000`/`100` as placeholders only so preview/save cannot submit them; verify both success and failure paths.
- [x] 5.4 Ensure preview and save use only the re-anchored values and add a test where the symbol changes but the user does not edit the center; verify the engine receives the new center and symbol.

## 6. Monetary surfaces and quote labels

- [x] 6.1 Pass `quote_asset`, `price_precision`, and `amount_precision` from `BotController` to the bot list, detail, and edit pages and apply the quote-aware formatter to prices, inventory, PnL, fees, capital, and risk values; verify with `Bots/Show` and `Bots/Index` feature tests for `BNB/BTC`.
- [x] 6.2 Update the backtest and sweep pages to format prices, equity, PnL, fees, capital, and swept center prices with the run's quote asset and relevant precision; verify the backtest dashboard feature tests with a `BNB/BTC` run.
- [x] 6.3 Label risk-limit values with the bot's quote asset on the bot detail, and make the account-scope risk-limit form neutral with the explanation that the limit applies separately in each bot's quote asset; verify with the risk-limit feature tests.
- [x] 6.4 Update `PlanPreview.vue`, `EquityChart.vue`, and `Bots/Edit.vue` change-history formatting to use the quote-aware formatter; verify their page tests and `npm run build`.
- [x] 6.5 Grep the frontend for remaining `formatMoney(`/`formatSignedMoney(` calls without a `quote` option on monetary surfaces and fix each one; record the grep command and result in the task notes.

## 7. Dashboard mixed-quote presentation

- [x] 7.1 Update `Dashboard.vue` to render one labelled PnL figure per quote asset and one equity chart/metrics block per `series` entry; verify with a mixed-quote dashboard test that no combined figure appears.
- [x] 7.2 Update the headline and empty states so each asset shows its own latest value and capture time, including when series have different latest times; verify the headline feature tests never sum mixed assets.
- [x] 7.3 Update `docs/dashboard.md` for per-quote equity and PnL and verify `DashboardDocsTest` passes.

## 8. Documentation and fixtures

- [x] 8.1 Update `docs/exchanges.md` for quote-derived fee currency and BNB/BTC examples and verify `ExchangeDocsTest` passes.
- [x] 8.2 Update `docs/risk.md` for quote-denominated limits and the neutral account-scope explanation and verify `RiskDocsTest` passes.
- [x] 8.3 Update `docs/bot-parameters.md` and `docs/live-trading.md` so examples and any canary valuation state their quote asset; verify the documented commands and examples match the implementation.
- [x] 8.4 Add `BNB/BTC` fixtures to the bot, backtest, and sweep factories or seed data where they improve coverage; do not change existing BTC/USDT defaults unless a test requires it, and verify the affected tests.
- [x] 8.5 Grep `app/`, `engine/`, and `resources/js/` for `'USDT'`, `"USDT"`, `BTC/USDT`, and `formatMoney(` and classify every remaining occurrence as intentional (USD-like explicit quote, fixture, or marketing copy) or fixed; record the classification in the task notes.
- [x] 8.6 When syncing or archiving the change, update the main `openspec/specs/money-formatting/spec.md` Purpose from "two-decimal money" to quote-aware monetary amounts and precision-preserving quantities.

## 9. Verification

- [x] 9.1 Run the full PHP suite with the project's PostgreSQL test overrides and verify it passes.
- [x] 9.2 Run `go test ./...` from `engine/` and verify it passes.
- [x] 9.3 Run `npm run test:js` and `npm run build` and verify both pass.
- [x] 9.4 Run `vendor/bin/phpstan analyse --memory-limit=1G --no-progress` and `vendor/bin/pint --dirty` and verify both pass.
  - Note: the bind-mounted one-off container cannot resolve the worktree's gitdir, so `pint --dirty` reports "only available when using Git." `pint --test` was run over every PHP file changed from `main` instead; it passed after formatting four files left by earlier groups.
- [x] 9.5 Create a paper `BNB/BTC` bot in the running app, verify the plan prices, capital, PnL, fees, risk labels, and dashboard series all show BTC units, and record the observed values.

## Workflow follow-up

- Archive the change after review and verification are complete.

## Implementation notes

### 6.5 and 8.5 frontend and quote-fallback grep

Command:

```bash
grep -rn "formatMoney(\|formatSignedMoney(" resources/js --include='*.js' --include='*.vue' \
  | grep -v 'money.js\|money.test.js'
grep -rn "'USDT'\|\"USDT\"" app engine resources/js --include='*.php' --include='*.go' --include='*.js' --include='*.vue'
grep -rn "BTC/USDT" app engine resources/js --include='*.php' --include='*.go' --include='*.js' --include='*.vue'
```

Classification:

- Every production `formatMoney`/`formatSignedMoney` call now passes a `quote`; no unqualified call remains. The only unqualified hits are the formatter implementation and its unit tests.
- Production `app/` has no `'USDT'` or `"USDT"` literal.
- Production Go has no `'USDT'`/`"USDT"` or `BTC/USDT` literal outside `_test.go` fixtures; the symbol module tests intentionally cover `USDT` and `BNB/BTC` inputs.
- Production frontend occurrences are intentional: `money.js` lists USD-like assets, `Create.vue` starts on `BTC/USDT` and shows it as a placeholder, and tests use `USDT`/`BTC/USDT` fixtures.
- `BTC/USDT` in Go files is confined to test fixtures and benchmarks. No runtime default remains.

### 9.5 manual BNB/BTC observation

A one-off verification script (removed after the run) used the worktree code against
the running `engine` service and the migrated test PostgreSQL database inside a
rolled-back transaction. It created a paper `BNB/BTC` bot with capital `0.048 BTC`,
center `0.008`, arithmetic spacing `0.0001`, quantity `0.001`, then applied a
paper buy fill and captured one equity snapshot. Observed values:

- Plan center `0.008`, six distinct levels from `0.0077` to `0.0083`, buy notional
  `0.0000234 BTC`, sell notional `0.0000246 BTC`; no level collapsed to `0.01`.
- Capital `0.0480000000000000 BTC`; after the fill quote inventory
  `0.047991992 BTC`, base inventory `0.001 BNB`, realized P&L
  `-0.000000008 BTC`, fees paid `0.000000008 BTC`.
- Paper fill fee currency `BTC`, fee `0.000000008`, proving the fee is not
  recorded as USDT.
- Risk limits remained the scalar defaults (`1000`, `100`) and are applied in the
  bot's BTC quote asset; the bot detail labels them with `BTC`.
- Dashboard `pnl_by_quote` returned one group: `BTC` realized `-0.000000008`,
  unrealized `0.000002`; no USDT group or combined figure.
- Equity history returned one `BTC` series with latest equity `0.04800199 BTC`,
  `legacy_count` `0`, and a single collecting point.
- `formatMoney` rendered capital `0.048`, plan price `0.0077`, notional
  `0.0000234`, fee `0.00000001` (at 8-decimal amount precision from the exact
  `0.000000008`), realized `-0.00000001`, unrealized `+0.000002`, and equity
  `0.04800199`.
