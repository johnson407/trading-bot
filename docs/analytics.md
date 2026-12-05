# Equity analytics

The dashboard keeps a rolling, account-level history of equity so you can see whether the account is growing and how deep its drawdowns have been. It is not a per-bot performance report, and it does not reconstruct history that predates the feature.

## Capture

`analytics:capture-equity` runs every configured interval and writes one row per owner and quote asset to `equity_snapshots`. A user with bots quoted in `USDT` and `BTC` therefore gets two rows sharing one capture time.

| Setting | Default | Environment |
| --- | --- | --- |
| Capture interval | 5 minutes | `ANALYTICS_CAPTURE_INTERVAL_MINUTES` |
| Retention | 90 days | `ANALYTICS_RETENTION_DAYS` |
| Default chart range | 30 days | `ANALYTICS_DEFAULT_RANGE_DAYS` |
| Chart point cap | 500 | `ANALYTICS_CHART_POINTS` |

The schedule uses `withoutOverlapping`, so a slow capture does not stack runs. Only users with at least one bot are captured, including users whose bots are all archived. Bots are grouped by `Symbol::quote($bot->symbol)`; a bot with a malformed symbol is skipped with a log entry instead of being assigned an invented quote asset. A failure for one account is logged and skipped; other accounts are still captured.

### Bucket idempotency

`captured_at` is floored to the start of the current capture interval. For example, with a 5-minute interval, a run at 12:07:30 writes 12:05:00. Re-running in the same bucket updates the row for each quote asset rather than adding another, so the unique `(user_id, captured_at, quote_asset)` constraint and `upsert` make capture safe to retry. A partial unique index keeps legacy null-quote rows from duplicating.

## Equity definition

For each bot, including archived bots, values are summed only with other bots that share the bot's quote asset:

```
quote value = quote_inventory
base value  = base_inventory * mark price
equity      = quote value + base value
```

Archiving never sells inventory, so an archived bot still contributes its quote
and base inventory, realized P&L, fees, and bot count to its quote-asset row.
This keeps account equity and P&L continuous across archiving; operational counts
and bot lists exclude archived bots.

The mark price is `settings.mark_price` when positive, then `average_entry_price` when positive, then zero. A bot with neither mark nor average entry contributes only its quote inventory. A quote-only bot contributes only its quote inventory.

Unrealized P&L is `(mark price - average_entry_price) * base_inventory` when base inventory is positive and a mark exists; otherwise it is zero. Realized P&L, fees, and the bot count are stored alongside equity.

All arithmetic uses the project's decimal helper, not floating point. Snapshot columns store 8 decimal places while bot balances can carry up to 16, so captured values are rounded to 8 decimals and `equity` equals the stored quote value plus the stored base value within the same row.

### Mixed quote assets

Rows are never added across quote assets. A `BTC/USDT` bot and a `BNB/BTC` bot produce a `USDT` row and a `BTC` row sharing one capture time. Each row keeps its own quote value, base value, realized and unrealized P&L, fees, equity, and bot count. The history API returns one series per quote asset, and the dashboard plots and labels each series independently; there is no combined account total and no conversion between assets.

## History is forward-only

Snapshots begin when the feature is deployed. There is no backfill from fills or inventory ledger entries. Rows captured before per-quote recording keep `quote_asset = null`, are reported as legacy, and are never included in a quote series or rewritten with a quote asset inferred from current bot state. A newly deployed dashboard shows an empty "collecting" state until at least two captures exist for a quote asset.

The historical tables remain the source of truth for trades and balances; analytics only deletes its own snapshots during retention.

## Retention

`analytics:prune-equity` runs daily at 03:15 UTC and deletes snapshots older than the retention window. Pass `--days=` to override the configured default for one run:

```bash
php artisan analytics:prune-equity --days=30
```

Invalid or non-positive values fail without deleting anything. Pruning never touches fills, inventory ledger entries, risk events, activity logs, orders, or alerts.

## Dashboard

`/dashboard` adds an equity section driven by the selected range: 7, 30, or 90 days, defaulting to 30. It shows one labelled series per quote asset with that series' own period return, peak equity, and maximum drawdown, then downsamples each curve to the configured point cap for rendering. Each series reports its own latest point and capture time, so two assets may not share a latest time. A legacy count explains pre-migration rows without plotting them.

Metrics are computed from the full range before downsampling and independently per quote asset. The chart refreshes on its own one-minute partial reload; the five-second summary poll also refreshes `pnl_by_quote` so per-asset P&amp;L stays current.

### Metric formulas

For each quote-asset series, with snapshots ordered oldest to newest:

- **Period return** = `(end equity - start equity) / start equity * 100`, rounded to two decimals. It is unavailable when the start equity is zero or negative, rather than showing a fabricated percentage.
- **Peak equity** = the highest equity in the full range.
- **Maximum drawdown** = the largest peak-to-trough decline in the full range, as a positive percentage: for each point, `(running peak - equity) / running peak * 100`, taking the maximum.

An empty range has no history and shows the empty state. A single snapshot in a series is shown as collecting, renders its point on that series' chart, and has no metrics; the page does not invent zeros for return, peak, or drawdown. Metrics always use every snapshot in the series range, even when the chart is downsampled to the point cap.

## Tests

| Behavior | Test |
| --- | --- |
| Snapshot sums and bucket idempotency | `EquitySnapshotterTest` |
| Archived bots, all-archived accounts, and per-quote rows | `BotArchiveTest`, `EquitySnapshotterTest` |
| Capture command | `EquityCaptureCommandTest` |
| Retention and source preservation | `EquityRetentionTest` |
| Per-quote series, metrics, latest times, and legacy rows | `EquityHistoryTest` |
| Dashboard range, grouped P&L, and per-quote charts | `DashboardTest`, `EquityAnalyticsIntegrationTest` |
| Capture-to-dashboard flow | `EquityAnalyticsIntegrationTest` |
