# Design

## Context

See `proposal.md` for motivation. The current system has three independent symbol splitters (PHP, Go, JavaScript), each willing to fall back to `USDT`; a money formatter that always emits two decimals; a create form whose price-dependent defaults are literal BTC/USDT values; and an analytics pipeline that stores one cross-quote total per user bucket. The specs in this change define the required behavior; this document records the technical choices that satisfy them.

The constraints that shape the approach:

- Money and quantity arithmetic stays in bcmath-backed decimal strings on the PHP side and decimal strings in Go; no floats enter monetary paths.
- Canonical symbols are stored on bots and backtest runs. Orders and fills resolve the canonical symbol through their bot; no order or fill symbol column is added.
- Migrations are forward-only, and existing `equity_snapshots` rows cannot be decomposed retroactively into quote assets.
- The live gate, credential checks, confirmations, and order-safety paths must not change.

## Goals / Non-Goals

**Goals:**

- One symbol contract shared by PHP, Go, and JavaScript, with no invented quote asset.
- Quote-aware and precision-aware formatting that preserves small crypto-quoted values on every monetary surface.
- A create flow that cannot submit a ladder anchored to a different symbol's price.
- Fill fees, inventory, PnL, risk limits, and equity grouped by the actual quote asset.
- A forward-only data migration that keeps legacy snapshots readable but excludes them from per-asset history.

**Non-Goals:**

- Converting between quote assets or valuing one quote asset in another. No FX or cross-rate service is introduced.
- Redesigning the grid strategy, order placement, or risk thresholds.
- Changing the live-trading gate, confirmation phrase, credential handling, or exchange allowlist.
- Backfilling historical equity snapshots with invented per-asset values.
- Adding `symbol` columns to orders or fills; attribution through the bot is sufficient.
- Reworking the whole charting library; the existing chart component is reused per series.

## Decisions

### 1. One symbol module per runtime

Add:

- `app/Domain/Support/Symbol.php` — `Symbol::parse(string): ParsedSymbol`, `Symbol::quote(string): string`, `Symbol::base(string): string`, `Symbol::normalize(string): string`, and venue helpers for Binance/MAX.
- `app/Domain/Support/ParsedSymbol.php` — immutable `base` and `quote` values plus `canonical()`.
- `engine/internal/symbol/symbol.go` — `Parse`, `Quote`, `Base`, `Binance`, `Max`, and `NoSeparatorUpper`.
- `resources/js/Support/symbol.js` — `normalizeSymbol`, `quoteAsset`, `baseAsset`, `isValidSymbol`, and `venueSymbol`.

All three normalize by trimming whitespace and uppercasing, reject a missing/extra separator, reject segments outside 2-12 alphanumerics, and reject identical base and quote assets. PHP request validation and the JS form normalize the symbol before applying the pattern. `resources/js/Support/accountSnapshot.js` imports `quoteAsset` and the validation helper from `symbol.js` instead of keeping a second splitter. Consumers that previously used `explode('/')[1] ?? 'USDT'` call `Symbol::quote` and fail closed on an invalid symbol.

**Alternatives:** keep the local helpers and only remove the fallbacks. Rejected because the three copies already drift and a single contract is testable. Normalizing only in the adapters was rejected because it hides invalid stored data and leaves request validation inconsistent.

### 2. Quote-aware formatter with a required quote asset

`resources/js/Support/money.js` gains:

```js
formatMoney(value, { quote, precision = null, precisionType = 'amount' } = {})
formatSignedMoney(value, options)
```

- `quote` is required. A missing quote throws in development and fails a unit test rather than silently using `USDT`.
- `precisionType: 'price'` uses the market price precision when supplied, otherwise an adaptive rule capped at eight decimals.
- `precisionType: 'amount'` uses the quote asset's amount precision when supplied, otherwise the greater of the amount and price precision when only price precision is known.
- If a non-zero amount would still round to zero, the formatter extends to the minimum precision that preserves it, up to the 16-decimal storage precision.
- USD-like quotes (`USD`, `USDT`, `USDC`, `BUSD`, `FDUSD`, `TUSD`, `DAI`, plus `config/money.php` equivalents) render **amounts** at two decimals; non-zero dust below `0.01` renders as `<0.01`, and true zero renders as `0.00`. The two-decimal and dust rules do not apply to prices: `precisionType: 'price'` uses the supplied precision or the adaptive price fallback even for USD-like quotes.
- Rounding is done on the decimal string with `BigInt`, not `Number`, so `0.00000001` is preserved.
- Decimal and signed-zero normalization stays as it is today.
- `formatQuantity` is unchanged.

`config/money.php` exposes `usd_like_quotes`, `max_fraction_digits` (16), and `default_price_fraction_digits` (8); `HandleInertiaRequests` shares them as a `money` prop; `app.js` calls `configureMoney()` once so every page and unit test uses the same set. Call sites that render a bot, backtest, sweep, dashboard, or risk value pass that value's quote asset and the appropriate price or amount precision.

**Alternatives:** switch every call to an eight-decimal formatter. Rejected because it makes USDT amounts noisy and breaks the established USD-like presentation. Add a separate `formatPrice` everywhere. Rejected because PnL, fees, and capital need the same rule, and a second formatter invites drift; `gridActivity.js` delegates to `formatMoney` with `precisionType: 'price'`.

### 3. Symbol-change re-anchoring is a pure calculation plus one watcher

Put the calculation in `resources/js/Support/botSetup.js` so it is unit-testable without mounting Vue:

```js
reanchorForSymbol({ previousSymbol, nextSymbol, form, market, spacingType })
```

It returns new values for `center_price`, `spacing_value`, `order_quantity`, `trailing_distance`, `min_spacing`, `max_spacing`, and `max_order_quantity`. Rules:

- Center becomes `market.last` when market data is available; otherwise center is cleared.
- When `spacingType` is `arithmetic`, absolute `spacing_value`, `min_spacing`, `max_spacing`, and `trailing_distance` scale by `nextMarketPrice / previousCenterPrice` when the previous center is positive; otherwise they are cleared.
- When `spacingType` is `geometric`, the `spacing_value` fraction is left unchanged. Only the center is replaced, and absolute trailing distance, min spacing, and max spacing are scaled by the price ratio or cleared when the previous center is not positive.
- Order quantity is derived from capital, level count, and the new center, truncated to the market amount precision.
- A missing/zero price clears the dependent fields rather than inventing a value.

`Bots/Create.vue` watches the symbol, skips the initial mount and source-backed mode, calls the market-data endpoint for the new symbol, then applies the result once. The existing preview watcher sees the new values and recalculates. The explicit "Use current price" button replaces only the center price; it does not rescale spacing or order size because the symbol did not change. On initial mount the form fetches the starting pair's market price. If that fetch fails, price-dependent fields stay empty, `50000` and `100` remain placeholders only, the form shows that market data is unavailable, and preview/save cannot submit the placeholders. The edit flow does not re-anchor because `Bots/Edit.vue` keeps the symbol fixed for the bot's lifetime.

**Alternatives:** clear every field on symbol change. Rejected because it forces users to re-enter capital-relative values. Switch arithmetic spacing to percentage automatically. Rejected because it silently changes the user's spacing model; scaling arithmetic values preserves the intended percentage, while a geometric fraction already is the percentage.

### 4. Fee currency is derived at the fill boundary

- `PaperExchangeClient` records the fee in `Symbol::quote($symbol)`.
- `CcxtExchangeClient::mapOrder(array $order, ?string $requestedSymbol = null)` receives the canonical bot symbol from `order()` and `openOrders()`. `mapFeeCurrency(array $order, string $canonicalSymbol)` prefers the exchange-reported fee asset, then the canonical symbol's quote, and fails closed when neither is available.
- `ExchangeOrder` and `FillData` lose their `'USDT'` default and require an explicit fee currency (nullable only for "unknown", never silently USDT).
- `LiveModeGuard`, `InventoryLedger`, and `FeeResolver` derive quote through `Symbol`.
- Go `exchange.Binance` passes the symbol into `orderFromMap`; a response without `fills` uses the quote asset. `exchange.MAX` does the same. `runtime` and `backtest` use `symbol.Quote`; `backtest/configuration.go` rejects an empty symbol instead of defaulting to `BTC/USDT`.
- Existing bots, backtest snapshots, or plan requests with empty symbols are audited before deployment. They are backfilled from their bot/run when possible; otherwise they fail with an explicit, user-visible error rather than being silently treated as BTC/USDT.
- `InventoryLedger` and `runtime/livestore.go` keep the existing rule: only a quote-asset fee changes quote inventory and realized PnL.

**Alternatives:** label all fees as the quote asset even when the exchange reports a third asset. Rejected because it would corrupt inventory and PnL; the reported asset must win.

### 5. Equity snapshots gain a nullable quote-asset column

Migration:

```sql
ALTER TABLE equity_snapshots ADD COLUMN quote_asset VARCHAR(12) NULL;
DROP INDEX equity_snapshots_user_id_captured_at_unique;
CREATE UNIQUE INDEX equity_snapshots_user_captured_asset_unique
  ON equity_snapshots (user_id, captured_at, quote_asset);
CREATE UNIQUE INDEX equity_snapshots_user_captured_legacy_unique
  ON equity_snapshots (user_id, captured_at)
  WHERE quote_asset IS NULL;
CREATE INDEX equity_snapshots_quote_asset_index ON equity_snapshots (quote_asset);
```

`EquitySnapshotter` groups each user's bots by `Symbol::quote($bot->symbol)` and upserts one row per `(user, captured_at, quote_asset)`, with `bot_count` counting that quote asset's bots only. Rows sharing a `captured_at` form one account snapshot. A bot with a malformed symbol is skipped with a log entry rather than assigned to a quote asset. Legacy rows keep `quote_asset = null` and are never included in a quote series. The numeric columns are widened from `(20,8)` to `(32,16)` in a forward-only migration so a small crypto-quoted equity or fee is not rounded to zero at storage time.

`EquityHistory::forUser` returns a `series` array, one entry per quote asset, each with `points`, `metrics`, `latest`, and `collecting`. Each series' `latest` and capture time are independent, so mixed-quote series may not share the same latest `captured_at`. It also returns `legacy_count` and the existing range metadata. Metrics are computed independently per series. When only one series exists, the legacy `points`/`metrics`/`latest` aliases may be retained for compatibility, but the dashboard reads `series` so mixed accounts never combine values.

`DashboardController` groups realized/unrealized PnL by `Symbol::quote($bot->symbol)` and returns `pnl_by_quote`; `Dashboard.vue` renders one labelled PnL figure per asset and one equity chart per series. `Bots/Show`, `Bots/Index`, backtest pages, sweep pages, and risk-limit pages receive the quote asset and the relevant price or amount precision and pass them to the formatter.

**Alternatives:** a child `equity_snapshot_buckets` table. Rejected for an extra join and more migration surface; the nullable column keeps capture and read queries simple. A JSON `buckets` column. Rejected because per-asset queries, indexes, and retention become harder. Converting historical rows. Rejected because the original breakdown was never stored.

### 6. Risk limits stay scalar but are labelled per bot quote asset

The configured numeric limit is not converted. Each bot compares its projected notional and daily loss in its own quote asset against the scalar limit. Per-bot risk surfaces name that bot's quote asset. The account-scope form stays neutral: it states that the numeric value is applied separately in each bot's quote asset and does not show a single asset label. This is the smallest change consistent with the specs and avoids inventing a conversion layer or a per-asset limit schema in this change.

**Alternatives:** per-quote limit buckets. Rejected as a larger product/schema change; it can be a follow-up if operators need distinct caps per quote asset. USDT-normalizing all limits. Rejected because it requires conversion rates the system does not have. Requiring a quote asset on the account form. Rejected because one scalar account limit applies to every bot's own quote asset.

## Risks / Trade-offs

- [Broad formatter call-site change can miss a surface] → Make `quote` required so a missed call fails a unit test, add a grep checklist in tasks, and add page-level feature tests for BNB/BTC.
- [Market amount precision is missing or inconsistent across venues] → Fall back to the bounded adaptive rule and extend to preserve non-zero amounts up to 16 decimals; never fall back to 2dp for a non-USD amount.
- [Mixed-quote dashboard is a visible product change] → Show one labelled series per asset rather than a broken total; update `docs/dashboard.md` and the dashboard feature tests together.
- [Legacy equity rows disappear from history] → Return `legacy_count` and a short legacy notice; do not reinterpret old rows.
- [Non-USDT paper PnL changes because fees are now charged in the quote asset] → This is the intended correction; add a paper fill test asserting BTC fee accounting for BNB/BTC.
- [Unique-index migration fails if duplicate rows exist] → The old unique key guarantees no duplicate `(user, captured_at)`; verify in a pre-migration check, create the new non-null unique index, and keep the partial unique index for legacy null rows.
- [Risk limits remain scalar] → Label per-bot surfaces clearly and document that a shared numeric limit applies separately in each bot's quote asset; defer per-asset limits.
- [Legacy empty symbols fail after removing defaults] → Audit stored bots and backtest snapshots before deployment, backfill from the owning bot/run where possible, and return an explicit error for the remainder.

## Migration Plan

1. Add `quote_asset` as nullable, replace the old unique index, add the non-null unique index and the partial unique index for legacy null rows, and add the quote-asset index. Existing rows stay valid and become legacy.
2. Audit and repair empty bot/backtest symbols before enabling the new rejection paths.
3. Deploy the model, snapshotter, history, dashboard, and formatter changes together. New captures write one row per quote asset per `captured_at`.
4. Run a verification query: new rows have a non-null `quote_asset`; legacy rows remain null; no `(user_id, captured_at, quote_asset)` duplicates; no duplicate `(user_id, captured_at)` rows with null `quote_asset`.
5. Rollback is forward-only in practice: reverting to the old unique key requires deleting or aggregating multi-quote rows. If rollback is required, stop capture, aggregate each `(user, captured_at)` group into one row, then restore the old index.

## Open Questions

None. The remaining unknowns are implementation details (exact precision values returned by each venue) and are handled by the adaptive fallback already defined in the specs.
