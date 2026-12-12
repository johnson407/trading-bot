# Dashboard

The dashboard is an authenticated Inertia.js + Vue 3 application. All pages below
require `auth` and (except profile/auth pages) verified email. Every bot,
credential, alert, and control action is authorized against the authenticated user.

## Authentication

Breeze provides registration, login, password reset, email verification, and
profile management. Guests are redirected to `/login`; unauthenticated access to a
bot, credential, or control endpoint is rejected. `AuthorizationTest` covers guest
redirects, owner access, and cross-user denial.

## Dashboard — `GET /dashboard` (`dashboard`)

Shows bot counts by state, realized and unrealized P&L grouped by quote asset, the account
equity history, and the ten most recent activity rows for the signed-in owner.
The account equity headline and chart occupy the main panel; triage and fleet
counts sit in an operations rail beside it. Counts cover active (non-archived)
bots, while realized and unrealized P&L include archived bots so their residual
balances remain visible. P&L is grouped and labelled by quote asset and is never
added across assets: a `BTC/USDT` bot and a `BNB/BTC` bot show a `USDT` figure and
a `BTC` figure instead of one combined number. Recent activity for an archived
bot shows its name as plain text rather than a link.
It also shows a warning when the Go engine heartbeat is missing or expired. The
warning is informational only: it never pauses bots, cancels orders, or activates
the kill-switch, and it refreshes with the same five-second partial reload.

A **Needs attention** panel lists only non-archived bots that need operator action:
bots paused by the engine, bots missing a successful tick, and bots with an error.
Each row shows issue badges, the last tick and last successful tick, and the
engine's reason. The panel stays in place and shows **All bots healthy** when no
bot needs attention; a bounded, keyboard-scrollable list keeps the fleet summary
visible when many bots need action. Stale detection requires a fresh heartbeat, a
known engine start time, at least one full stale threshold of engine uptime, and a
running bot whose desired status is also running; the threshold is
`max(180 seconds, bot interval + 30 seconds)`. This keeps an engine restart from
briefly flagging every running bot as stale.

For an engine-paused paper bot the row offers a one-click **Resume** via
`bots.start`. For a live bot the row links to the bot detail page instead, so the
existing exact `<bot name> on <exchange>` confirmation and live gate are never
bypassed. A resume records a `bot.started` activity with `resumed: true`. The
button shows **Resuming...** until the next five-second poll or the redirect
completes; if the bot is still paused, the row reports that the engine has not
confirmed and allows a retry. Failed resumes render the control action's `action`
or `confirmation` error above the panel, so the error remains visible even if the
row changes state. Stale and error rows have no resume action.

The equity section accepts `?range=7`, `?range=30`, or `?range=90`; an omitted or
unknown range falls back to the configured 30-day default. It renders one labelled
account equity series per quote asset, each with its own chart, period return,
peak equity, maximum drawdown, latest snapshot, and snapshot time. Series are
never plotted together and a mixed-quote account has no combined headline or
combined P&L. Each series may have a different latest capture time, and the
headline for each asset stays on that series' latest row when the range changes.
A range with no snapshots for a series shows an empty state, and a series with
fewer than two snapshots is marked as collecting without fabricated metrics.
Legacy rows captured before per-quote recording are counted in a short notice and
are not plotted. The section refreshes independently every minute, while the
summary and recent activity keep their five-second partial reload. See
[analytics.md](analytics.md) for capture cadence, formulas, and retention.

Feature test: `tests/Feature/DashboardTest.php`.

## Global engine status bar

Every authenticated page shows a compact status bar under the primary navigation.
It fetches `/health/engine` immediately and every ten seconds, parsing the JSON
body even on a 503. A module-level cache limits the tab to one request per ten
seconds across Inertia navigation, and an in-flight request is reused rather than
duplicated. The heartbeat includes `started_at`, `live_trading`, and
`market_data` (`configured`, `mode`, `degraded`, `reason`, `symbols`,
`last_message_at`); see [engine.md](engine.md) for the wire format.

The bar reports three independent states:

- **Engine:** **Engine up** means the heartbeat is fresh, not that every readiness
  check passed. **Engine down** shows the last-seen time, or **never**, and states
  that this is a warning only: bots are not paused, orders are not canceled, and
  the kill switch is not activated.
- **Feed:** **Feed live** for a healthy WebSocket feed, **REST fallback** when the
  feed is degraded or using REST, **Feed idle** when configured without symbols,
  **Feed off** when market data is not configured, and **Feed unknown** when the
  engine did not report the status.
- **Live:** **LIVE ON** in red when the engine reports the live gate open,
  **Live orders blocked** when it is closed, and **Live unknown** when the field
  is absent.

When the heartbeat is unavailable, the feed and live states are **unknown**
rather than stale claims from the last successful poll. The bar is a compact
global indicator; the dashboard's prominent heartbeat warning remains. It uses a
`role="status"` live region that announces only engine/feed/live state
transitions, not every poll.

## Bot list — `GET /bots` (`bots.index`)

Shows the signed-in user's active bots with name, symbol, exchange, mode, status,
open-order count, realized P&L, unrealized P&L, and last tick. The **Archived**
link opens the same page with `?archived=1`, listing only archived bots with a
per-row **Restore** action. Archived names are plain text rather than links, and
the archived view hides **Create bot** and the **Kill switch**. The page polls
every five seconds with `router.reload({ only: ['bots'] })`, preserving scroll,
component state, and the current query string. Bots belonging to other users never
appear. On the active view the header places a danger-styled **Kill switch**
button beside **Create bot**; it opens the confirmation page.

Feature tests: `tests/Feature/BotListTest.php`,
`tests/Feature/BotArchiveTest.php`.

## Create bot — `GET /bots/create` (`bots.create`) and `POST /bots` (`bots.store`)

The page has two modes. **Quick setup** asks for name, exchange, symbol, capital,
and center price, then derives the ladder from a preset. Price-dependent fields
start empty: `50000` and `100` are placeholders only. The page fetches the
starting pair's market price on mount and on every symbol change, replaces the
center price, scales arithmetic spacing and absolute distances by the
new-to-old price ratio, keeps geometric spacing fractions unchanged, and
re-derives order quantity from capital, levels, and the new center. If market
data is unavailable the stale center and price-dependent values are cleared and
preview/save stays blocked until the user enters a center price manually. **Advanced** exposes the
full parameter set: strategy, fee rate, center price, level count, spacing
type/value, order quantity, and strategy-specific parameters (trailing distance,
martingale size multiplier/caps, dynamic volatility min/max/multiplier/hysteresis/interval).
Switching from quick to advanced keeps every derived value, so the bot can be
fine-tuned without retyping it.

Quick-setup presets are symbol-agnostic: percentage spacing maps to geometric
spacing, and order quantity is derived from
`capital x utilization / (levels per side x center price)`. The four presets are
`balanced`, `tight`, `wide` (simple grid) and `trailing` (trailing grid); they
stay within the default 20-order and 1000-quote risk limits at the default
capital for a stablecoin quote (1000 quote units, raised to the symbol's
viability floor when higher). Martingale and dynamic grids remain advanced-only.

Capital is quote-denominated. A stablecoin-quoted pair uses its configured
default raised to the viability floor; a pair quoted in another asset derives
its default from the exchange minimums, center price, level count, and
configured buffer. A quote change clears typed capital, re-derives untouched
capital, and shows the required minimum. Asset-bearing labels use the symbol's
quote or base asset. Changing the exchange re-fetches market data and re-anchors
the center, arithmetic distances, and order size; distances are truncated to the
symbol's price precision, and a value that rounds to zero blocks preview and
save until it is corrected.

The form shows a live ladder preview before saving. It calls
`POST /bots/preview` (`bots.preview`), which asks the Go engine's internal plan
endpoint for levels, per-order size, notional totals, effective risk limits, and
advisories without writing anything. `GET /bots/market-data` (`bots.market-data`)
supplies the optional current-price button; it replaces only the center price and
leaves the spacing model and order size unchanged. When the exchange is unreachable the
form falls back to a manually entered center price.

The form also receives the owner's active credentials as
`[{id, exchange, label, testnet}]` with no keys or secrets, plus an optional
already-cached snapshot that is shown once the matching credential is selected.
Live mode requires selecting one credential explicitly; the form states whether
it is testnet or real. A revoked credential is absent from the selector and
remains in the credentials list as history. Changing the exchange clears a
credential that belongs to the previous exchange. A cold cache renders `snapshot: null` and the page
requests `GET /exchange-credentials/{credential}/account-snapshot`
asynchronously; page rendering never calls a private exchange endpoint. Snapshot
symbols are offered as suggestions only when the snapshot is usable and no
source run locks the symbol. Typing any `BASE/QUOTE` symbol remains available,
and a cold, stale, or unavailable snapshot never blocks paper creation.

The snapshot card shows the UTC capture time, stale/unavailable/partial/
truncated state, and whole-account free/used/total balances. Testnet credentials
label their balances as sandbox funds and the card states that the wallet is
shared and that a user may run at most one active live bot per exchange and
effective testnet mode. Paper mode labels balances as reference only; they never
seed paper capital or P&L. The `account-snapshot` throttle covers both snapshot
routes.

Live capital prefill is the only mode that uses a balance. The page uses the
selected symbol's quote asset and
`max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote)`, with
`trading.account_snapshot.capital_reserve_percent` (default 2) and
`capital_reserve_min_quote` (default 0). The display uses the quote-aware
`formatMoney()` at the quote asset's amount precision (two decimals only for
USD-like assets) while the untouched raw amount is submitted through
`submittedMoney()`.
A typed value, a source-run value, or a missing/non-positive quote balance is
never overwritten; switching back to paper restores the previous paper or
source-derived capital only while the prefill is untouched. The plan evaluator
and `LiveModeGuard` still decide whether the bot can be saved or started.

- Mode defaults to **paper**.
- Live mode requires a stored exchange credential and the live configuration gate.
  The form explains that testnet and real-money live are different and that a
  paper bot never promotes to live automatically.
- Invalid symbol, capital, levels, spacing, quantity, fee, strategy, missing
  strategy-specific parameters, unbuildable geometry, and orders below exchange
  minimums (when market data is available) are rejected with field errors.
- Advisory conditions never block saving: order count above the open-order cap,
  buy notional above the position cap, a center price far from the market, and
  unfunded sells. They are warnings, while risk limits stay enforced per order at
  tick time.
- Creation also creates the strategy configuration and user/bot risk limits, and
  records `bot.created`.
- Dynamic grids do not ask for spacing type or value; spacing comes from the
  volatility parameters.

A completed backtest or sweep run can open this page with
`source_backtest_run_id`. The server derives the exchange, symbol, strategy,
capital, fee, strategy configuration, and protective exits from the run's
immutable snapshot. The form forces advanced paper mode, shows a source banner,
locks the source fields, and leaves only the name editable. The bot is created
idle with the user's current risk limits and never starts automatically. The
backtest run detail page and sweep run rows expose **Create paper bot** only when
the run is completed, owned by the viewer, and its snapshot can build a bot.

Feature tests: `tests/Feature/BotCreationTest.php`, `tests/Feature/BotPreviewTest.php`,
`tests/Feature/MarketDataTest.php`, `tests/Feature/BacktestToBotTest.php`,
`tests/Feature/BacktestToBotUiTest.php`.

## Bot detail — `GET /bots/{bot}` (`bots.show`)

The page opens with a compact identity and action header: bot name, mode, status,
desired status, primary Start/Pause/Stop/Archive controls, and links to Edit,
**Grid activity**, and the activity log. A flat summary strip follows with
realized and unrealized P&L, fees paid, and base inventory. Open orders lead the
monitoring bands, with recent fills below; inventory and a bounded,
keyboard-scrollable grid ladder sit beside them. The ladder shows the plan side,
the actual open-order side when it differs, price, state, and level sequence.
Monetary values use the quote-aware formatter with the bot's quote asset and the
market's price or amount precision as appropriate, so a `BNB/BTC` bot labels its
prices, inventory, fees, and P&L in `BTC`. Quantities are base-asset amounts with
insignificant trailing zeroes trimmed but meaningful precision preserved. Empty states read
**No open orders.**, **No fills yet.**, and **No active grid yet.** Protective
exits and risk limits follow in a settings band. The mark price for unrealized P&L
is the bot's stored mark (latest tick), otherwise the average entry price — the
same source the bot list and dashboard use.

When the bot was created from a backtest, a collapsed **Backtest comparison**
disclosure sits at the bottom of the page and links to the source run. Expanding
it shows source and paper capital, net P&L, return percentages, fees, fills,
source maximum drawdown, and paper-minus-backtest deltas. Return deltas are
percentage points, not currency. A **Modified since creation** badge appears when
capital, fee rate, strategy configuration, or protective exits differ from the
source snapshot. Missing source metrics render as unavailable, zero capital
yields no return, and a bot with no source run shows no disclosure. If the source
run is deleted, the link clears and the disclosure disappears; the bot remains
usable. The expanded content includes a caveat that periods, close-only backtest
fills, live paper data, current risk limits, and post-creation edits can differ.

The page polls every five seconds for
`bot, grid, openOrders, recentFills, inventory, pnl, canArchive`, plus
`backtestComparison` when the bot has a source run; a new fill appears on the next
poll, and refreshing values does not collapse an expanded Backtest comparison.

Open orders have a **Cancel** action (`bots.orders.cancel`). It publishes
`order.cancel` to the engine and leaves the order row unchanged until the engine
confirms the cancellation.

Feature test: `tests/Feature/BotDetailTest.php`.

## Protective exits — `PATCH /bots/{bot}/exit-guard` (`bots.exit-guard.update`)

The bot detail page shows a **Protective exits** card for every bot state. The
owner can set an optional stop-loss percent, take-profit percent, range low, and
range high. Leaving a field blank disables that rule.

- Stop-loss and take-profit are percentages from the bot's average entry price;
  they require positive base inventory and an average entry.
- Range low/high are absolute mark-price bounds and work with or without
  inventory. When both are set, high must be greater than low.
- Stop-loss and take-profit must be greater than 0 and less than 100. Range
  values must be greater than 0. Percentages allow up to 4 decimal places and
  ranges up to 8; larger values are rejected rather than silently rounded.
- Saving flashes `Protective exits updated.` and records
  `bot.exit_guard_updated` with the before/after values.
- A trigger pauses the bot and cancels open orders; it never sells inventory and
  does not resume automatically. See [risk.md](risk.md) and
  [bot-parameters.md](bot-parameters.md).

Feature test: `tests/Feature/BotExitGuardTest.php`.

## Controls — `POST /bots/{bot}/start|pause|stop`

- **Start** (`bots.start`) moves idle/paused/stopped/error bots to running and
  clears the last error. Resuming an engine-paused bot whose desired status is
  already running records a separate `bot.started` activity with `resumed: true`;
  a second start while an idle bot is still idle does not duplicate the event.
- **Pause** (`bots.pause`) pauses a running bot while preserving open orders.
- **Stop** (`bots.stop`) pauses/cancels every open order and marks the bot stopped.

For live bots, start requires a confirmation string equal to `<bot name> on <exchange>`,
the `TRADING_LIVE_ENABLED` gate, and enough free quote balance. Creating a live bot
requires the same phrase; the error is reported on `live_confirmation`. Testnet
comes first: a credential marked `testnet` or `TRADING_EXCHANGE_SANDBOX=true`
routes Binance orders to `https://testnet.binance.vision`, and a custom relay is
refused. Production real-money live needs an explicit operator yes. Missing or mismatched
confirmation is returned as a `confirmation` error; other failures are returned as
an `action` error and leave the prior state unchanged. Cross-user control is
denied.

Feature test: `tests/Feature/BotControlTest.php`.

## Archive and restore — `DELETE /bots/{bot}` (`bots.destroy`) and `POST /bots/{bot}/restore` (`bots.restore`)

The detail page shows an **Archive** button only when the bot can be archived:
both its status and desired status are stopped, it has no pending, open, or
partially-filled orders, and, for a live bot, the engine heartbeat is fresh. A
newly created bot starts idle, so it must be stopped before it can be archived. The
button asks for confirmation and warns that residual inventory is not sold.
Archiving is a soft delete: the bot disappears from the active list, backtest and
sweep selectors, the alert bot filter, dashboard counts, and kill-switch
selection. Its orders, fills, grids, strategy configuration, inventory ledger,
risk events, activity, alerts, backtests, and sweeps are retained, and historical
views still show the bot name. An archived bot is inert: detail, edit, activity,
control, order-cancel, and exit-guard routes return 404, and the engine does not
tick it.

The archived view restores a bot in place; it returns to the active list still
stopped, with no automatic start or state change. Only the owner may archive or
restore a bot, and only an archived bot can be restored. A rejected archive is
reported as an `action` error and leaves the bot unchanged.

Feature test: `tests/Feature/BotArchiveTest.php`.

## Edit — `GET /bots/{bot}/edit` and `PATCH /bots/{bot}`

The edit form renders the same ladder preview as creation, evaluated from the
bot's current risk limits. The preview refreshes as editable fields change, and
the page shows a field-by-field diff of the values that will change. Owners may
edit idle or stopped bots. A **running paper** bot may also be edited after an
explicit confirmation; running live bots and paused bots are read-only. Editable
fields are name, capital allocation, fee rate, tick interval (1-3600 seconds),
and strategy parameters. Symbol, exchange, mode, and strategy are immutable;
submitted values for them are ignored.

For a running paper bot, the page shows a running banner, the field diff, the
ladder/order preview, and a confirmation checkbox. Saving without confirmation is
rejected and nothing changes. A confirmed structural strategy change or capital
change sets `reconcile_pending` and asks the engine to reconcile: the engine
cancels open orders, clears strategy state, and the next tick rebuilds the ladder.
Name-only, fee-only, and interval-only changes do not themselves cancel orders or
request a reconcile; the engine applies a new interval on its next due-check. An
overdue bot can still be paused by the stale-tick check, which cancels orders. If the
submitted values are unchanged, the page reports `No changes.` and persists
nothing.

Updates preserve the existing grid, strategy state, and inventory when the
structural strategy parameters (center, levels, spacing, quantity, or
strategy-specific limits) are unchanged. For an idle or stopped bot, changing
them sets a pending strategy reset; the next start clears strategy state before
trading. The edit page itself is viewable for any owned bot; live running and
paused bots show a read-only explanation and PATCH is denied. Activity records the
field diff and whether a strategy reset or reconcile was requested. If the engine
cannot be notified, the save is retained and an `engine` error explains that the
engine will retry the reconcile.

Feature tests: `tests/Feature/BotUpdateTest.php`, `tests/Feature/BotEditPageTest.php`,
`tests/Feature/BotEditUiTest.php`, `tests/Feature/BotPreviewTest.php`.

## Grid activity — `GET /bots/{bot}/grid-activity` (`bots.grid-activity`)

An owner-only, read-only view linked from the bot detail header. It shows a price
line from public exchange candles, each stored grid's levels clipped to that
grid's lifetime, fill and cancel markers, and a churn summary for the selected
window. Ranges are 1 hour, 6 hours, 24 hours (default), and 7 days; the window is
half-open, so an event exactly at the start belongs to it and one exactly at the
end does not. An unknown or missing `range` falls back to 24 hours.

Grid levels are drawn per ladder: the current ladder is emphasized, and while the
bot is not running it is labeled "current ladder, not necessarily trading".
Fills and cancels have independent show/hide controls. Cancels are all-cause:
grid replacement, re-arm, pause, stop, operator, and kill switch. The summary
reports exact fills, cancels, cancel-to-fill ratio, stored grid revisions, median
lifetime of stopped ladders replaced in the window, current spacing, and
dynamic-grid hysteresis. A revision is one stored `grids` row; restart re-arms
that reuse a ladder do not add one. The current ladder is excluded from the
median. Marker lists and ladders are capped; the page says when it is showing the
most recent subset while the summary keeps exact totals.

If public price history cannot be fetched, the page shows grids, markers, and
summary without a price line and states that price history is unavailable. If the
window contains no grids, fills, or cancels, the page shows an empty state even
when candles are available. The page includes an accessible table of the plotted
price points, fills, and cancels. It refreshes every 30 seconds only while the tab
is visible; hidden tabs do not poll.

Feature test: `tests/Feature/GridActivityTest.php`.

## Activity — `GET /bots/{bot}/activity` (`bots.activity`)

Shows the latest 100 activity entries and 100 risk events for one bot, newest
first, including severity, type, message, timestamp, and JSON context. Access is
limited to the bot owner.

Feature test: `tests/Feature/ActivityLogTest.php`.

## Settings — `GET /settings` (`settings.index`)

The Settings hub groups account configuration. It links to exchange credentials
and risk limits; each destination remains a separate, directly reachable page. It
also shows the effective default tick interval for new bots as a read-only
readout, floored at one second and sourced from `TRADING_TICK_INTERVAL`. The
Settings link in both primary navigations is active across these pages.

Feature test: `tests/Feature/SettingsUiTest.php`.

## Risk limits — `GET /settings/risk-limits` (`risk-limits.edit`) and `PATCH /settings/risk-limits` (`risk-limits.update`)

Edits the account-wide maximum position notional, maximum open orders, and daily loss limit. These apply to every bot without a bot-scope override. The form is deliberately neutral about the asset: it states that each numeric limit is applied separately in each bot's quote asset and is not converted between assets, and it shows no single asset label. Per-bot risk surfaces on the bot detail page label that bot's own quote asset. A successful save flashes `Risk limits updated.` and validation errors appear under each field. Reach the form through **Settings > Risk limits**.

## Kill switch — `GET /kill-switch` (`kill-switch.create`) and `POST /kill-switch` (`kill-switch.store`)

Reach the confirmation page from the danger-styled **Kill switch** button beside
**Create bot** on the bot list or from the dashboard quick link. The confirmation
page shows how many bots and open orders will be affected. Submitting the exact
phrase `KILL SWITCH` pauses every non-stopped bot for the user and cancels all open
orders in parallel. Per-bot cancellation failures are reported; the bots are
paused immediately regardless.

Feature test: `tests/Feature/KillSwitchUiTest.php`.

## Exchange credentials — `/settings/credentials` resource

Routes: `exchange-credentials.index`, `exchange-credentials.create`,
`exchange-credentials.store`, `exchange-credentials.edit`,
`exchange-credentials.update`, `exchange-credentials.destroy`,
`exchange-credentials.revoke`, `exchange-credentials.account-snapshot`, and
`exchange-credentials.account-snapshot.refresh`.

`index`, `create`, `store`, `edit`, `update`, `revoke`, and `destroy` are
available; `show` is intentionally omitted. The two snapshot routes are
read-only JSON endpoints described under the create page and in
[exchanges.md](exchanges.md).

- API keys, secrets, and passphrases are encrypted at rest and never rendered.
- List and edit responses expose a non-secret label, testnet or real status, and
  a masked key such as `abcd****5678`.
- A user may keep multiple labeled credentials per exchange; saving new secrets
  rotates the selected row, and creating a credential adds a new row.
- Revoking clears the stored secrets and keeps the label for bot history; a
  revoked credential is removed from bot selectors.
- Keys, the testnet flag, and revocation are refused while an active live bot is
  bound, and also while a stopped live bot still has pending, open, or partially
  filled orders; relabeling is always allowed. A revoked credential is read-only,
  so save a new one instead.
- Changing a live bot's bound credential requires a stopped bot with no
  outstanding orders and no fills; a bot that has traded must be recreated for
  the replacement account.
- The form defaults to testnet and offers Binance only.

Feature tests: `tests/Feature/ExchangeCredentialUiTest.php`,
`tests/Feature/ExchangeAccountSnapshotEndpointTest.php`,
`tests/Feature/ExchangeAccountSnapshotServiceTest.php`, and
`tests/Feature/ExchangeAccountReaderTest.php`.

## Alerts — `GET /alerts` (`alerts.index`)

Shows the signed-in user's operational alerts. The default **Grouped** view covers
the last 30 days, groups by alert type and bot, newest group first, 20 groups per
page. Each group shows the highest severity, type, bot link, latest message and
time, total count, and unread count. Expanding a group shows its five most recent
occurrences; **View all** opens the same group in the ungrouped **All alerts**
view with the bot filter preserved. **Mark group read** marks only unread alerts
up to the group's latest timestamp, so later occurrences stay unread.

The **All alerts** view keeps the previous 50-per-page ungrouped table: severity,
title, message, bot link when present, timestamp, and read state. An alert for an
archived bot shows the bot name as plain text. An optional bot filter narrows
both views to one active owned bot; another user's bot id, or an archived bot id,
is rejected with 404.

- `POST /alerts/groups/read` marks one grouped row read through its latest
  timestamp.
- `POST /alerts/{alert}/read` marks one owned alert read.
- `POST /alerts/read-all` marks all visible unread alerts read and honors the active
  bot filter.
- The shared `auth.unread_alerts` count drives the badge in both navigations.
- Critical incidents are also emailed after commit; warnings stay in-app. See
  [alerts.md](alerts.md) for the covered incidents and delivery details.

Feature tests: `tests/Feature/AlertInboxTest.php`,
`tests/Feature/AlertGroupedInboxTest.php`, `tests/Feature/AlertIntegrationTest.php`;
unit coverage: `tests/Unit/AlertGroupingTest.php`.

## Backtest parameter sweeps — `/backtests/sweeps`

Routes: `backtest-sweeps.index`, `backtest-sweeps.create`,
`backtest-sweeps.store`, and `backtest-sweeps.show`.

- **List** shows the signed-in owner's latest 100 sweeps with bot, symbol,
  timeframe, period, combination count, progress bar, derived status, and
  completed/failed/active counts. It polls every three seconds only while a sweep
  has active runs.
- **Create** offers only the owner's configured grid bots, the configured
  timeframes, date presets, comma-separated center/spacing/level inputs, a live
  combination count, and a warning when the count exceeds the configured cap. It
  posts to `backtest-sweeps.store`.
- **Detail** shows the swept value lists, derived status and progress, and one row
  per run with its center, spacing, levels, status, return, maximum drawdown, end
  reason, and an action. Each row links to the normal backtest detail page.
  Completed rows whose snapshot can build a bot also show **Create paper bot**,
  which opens `bots.create` with that run as the source; failed or incomplete rows
  do not. While any run is pending or running, the page polls the sweep, runs,
  compare URL, and active flag. When two to four runs have completed, it shows
  **Compare completed**, which opens the existing `backtests.compare` page.
- All four routes are inside the authenticated, verified group and are
  owner-scoped. Another owner's sweep returns 404. Sweep runs are ordinary
  backtests, so another owner's run is denied with 403 by the normal backtest
  authorization.
- A rejected create request returns field errors and creates no sweep or run. Only
  center price, spacing value, level count, and `levels_per_side` differ per run;
  everything else comes from the bot snapshot.

Feature test: `tests/Feature/BacktestSweepDashboardTest.php`.

## Polling and freshness

List and detail pages poll every five seconds, meeting the MVP's five-second
status target without WebSockets. The grid activity page polls every 30 seconds
and only while the tab is visible. Polls request only the changing props and
preserve scroll/state. Control actions use normal Inertia POSTs with CSRF
protection; a failed action never leaves a partial state change visible.

## Test map

| Flow | Route | Test |
| --- | --- | --- |
| Dashboard | `dashboard` | `DashboardTest` |
| Bot health triage | `dashboard` | `BotHealthTest` |
| Engine-paused resume | `bots.start` | `BotActionsTest` |
| Settings hub | `settings.index` | `SettingsUiTest` |
| Bot list | `bots.index` | `BotListTest` |
| Create bot | `bots.create`, `bots.store` | `BotCreationTest` |
| Backtest to bot | `bots.create`, `bots.store` | `BacktestToBotTest`, `BacktestToBotUiTest` |
| Bot detail | `bots.show` | `BotDetailTest` |
| Grid activity | `bots.grid-activity` | `GridActivityTest` |
| Backtest comparison | `bots.show`, `backtests.show` | `BotDetailTest`, `BacktestComparisonTest` |
| Protective exits | `bots.exit-guard.update` | `BotExitGuardTest` |
| Start/pause/stop | `bots.start`, `bots.pause`, `bots.stop` | `BotControlTest` |
| Archive/restore | `bots.destroy`, `bots.restore` | `BotArchiveTest` |
| Activity | `bots.activity` | `ActivityLogTest` |
| Kill switch | `kill-switch.create`, `kill-switch.store` | `KillSwitchUiTest` |
| Credentials | `exchange-credentials.*` | `ExchangeCredentialUiTest` |
| Account snapshot | `exchange-credentials.account-snapshot`, `exchange-credentials.account-snapshot.refresh` | `ExchangeAccountSnapshotEndpointTest`, `ExchangeAccountSnapshotServiceTest`, `ExchangeAccountReaderTest` |
| Alerts | `alerts.index`, `alerts.groups.read`, `alerts.read`, `alerts.read-all` | `AlertInboxTest`, `AlertGroupedInboxTest` |
| Backtest sweeps | `backtest-sweeps.index`, `backtest-sweeps.create`, `backtest-sweeps.store`, `backtest-sweeps.show` | `BacktestSweepDashboardTest` |
| Authorization | all bot/credential routes | `AuthorizationTest` |
