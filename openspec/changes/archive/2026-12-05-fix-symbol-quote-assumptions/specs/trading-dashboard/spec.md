# Spec Delta

## MODIFIED Requirements

### Requirement: Bot detail and grid view

The bot detail page SHALL show the bot's grid levels, open orders, recent fills, inventory, and realized and unrealized profit and loss. It SHALL label prices, inventory, fees, and profit and loss with the bot's quote asset. For a grid level with an open order whose side differs from the level's plan side, the page SHALL show both the plan side and the actual order side. The view SHALL update within five seconds of a change.

#### Scenario: Inspect a running bot

- **WHEN** a user opens the detail page of a running bot
- **THEN** the page shows its grid, open orders, recent fills, inventory, and profit and loss

#### Scenario: Label a BTC-quoted bot

- **WHEN** the bot trades `BNB/BTC`
- **THEN** its prices, inventory, fees, and profit and loss are labelled `BTC` and are not presented as `USDT`

#### Scenario: Opposite order at a plan level

- **WHEN** a grid level's plan side is buy but it holds an open sell order
- **THEN** the page shows the level's plan side and the order's actual sell side

#### Scenario: Reflect a fill

- **WHEN** a fill occurs
- **THEN** the detail page shows the fill and updated inventory within five seconds

### Requirement: Bot list detail

The bot list SHALL show each bot's name, symbol, exchange, mode, state, open-order count, realized profit and loss, and unrealized profit and loss, and SHALL reflect changes within five seconds. Each profit-and-loss value SHALL be shown in that bot's quote asset.

#### Scenario: View the bot list

- **WHEN** a user opens the bot list
- **THEN** each bot shows its exchange and unrealized profit and loss in addition to its existing columns

#### Scenario: Show quote-asset profit and loss

- **WHEN** the list contains a `BTC/USDT` bot and a `BNB/BTC` bot
- **THEN** each row's profit and loss uses its own quote asset and the rows are not summed together

#### Scenario: Follow activity from the detail page

- **WHEN** a user opens a bot's detail page
- **THEN** a link to that bot's activity log is available

### Requirement: Dashboard overview

The dashboard SHALL present an overview rather than a placeholder. It SHALL show the user's active bots by state, aggregate realized and unrealized profit and loss across active and archived bots grouped by quote asset, and recent activity, and SHALL refresh within five seconds. It SHALL NOT add profit and loss from different quote assets into one figure. It SHALL also show whether the trading engine heartbeat is currently available, as a warning only when it is missing or expired.

#### Scenario: Open the dashboard

- **WHEN** a signed-in user opens the dashboard
- **THEN** active bot counts, profit and loss grouped by quote asset including archived bots, and recent activity are shown

#### Scenario: Mixed quote assets stay separate

- **WHEN** the account has bots quoted in `USDT` and in `BTC`
- **THEN** the dashboard shows a `USDT` profit-and-loss figure and a `BTC` figure instead of one combined number

#### Scenario: Archived balances stay in the total

- **WHEN** a user archives a bot that still has realized or unrealized profit and loss
- **THEN** the dashboard's profit and loss for that bot's quote asset does not drop by the archived bot's amount, and the active bot counts no longer include it

#### Scenario: Archived activity is shown without a detail link

- **WHEN** recent activity references an archived bot
- **THEN** the activity shows the archived bot's name as plain text without a link to its detail page

#### Scenario: Dashboard freshness

- **WHEN** a bot's state or profit and loss changes
- **THEN** the dashboard reflects the change within five seconds

#### Scenario: Engine availability is visible

- **WHEN** the engine heartbeat is missing or expired
- **THEN** the dashboard shows the engine as unavailable as a warning and does not automatically pause bots or cancel orders

### Requirement: Equity history

The dashboard SHALL show an account equity-history section with a chart per quote asset, the selected range, and period return, peak equity, and maximum drawdown for each quote-asset series. It SHALL offer 7-, 30-, and 90-day ranges, defaulting to 30 days, and SHALL refresh without a full page reload at most once per minute. It SHALL NOT plot two quote assets as one series. Each series SHALL use its own latest capture time.

#### Scenario: Open the default range

- **WHEN** a signed-in user opens the dashboard
- **THEN** the equity chart and metrics cover the last 30 days

#### Scenario: Change the range

- **WHEN** a user selects the 7-day or 90-day range
- **THEN** the chart and metrics update to that period

#### Scenario: Show mixed quote assets separately

- **WHEN** history contains both `USDT` and `BTC` equity
- **THEN** the section shows a separate chart and metrics for each asset and no combined series

#### Scenario: Show an empty state

- **WHEN** no snapshots exist for the selected range
- **THEN** the section explains that equity history is still being collected

#### Scenario: Show a single point

- **WHEN** the selected range contains one row for a quote asset
- **THEN** the point is shown without performance metrics for that asset

#### Scenario: Series have different latest times

- **WHEN** the `USDT` series and the `BTC` series have different latest capture times
- **THEN** each chart and metrics block reports its own latest point and time, and no shared snapshot time is required

#### Scenario: Refresh without a reload

- **WHEN** a new snapshot is captured
- **THEN** the section reflects it without a full page reload within one minute

#### Scenario: Keep history private

- **WHEN** a user opens the dashboard
- **THEN** the equity history contains only that user's snapshots

### Requirement: Latest equity headline

The dashboard SHALL show the latest snapshot row for each quote asset as its headline, independent of the selected range, with each row's capture time. With one quote asset, it SHALL show that value and asset; with more than one, it SHALL show one labelled value per asset and each asset's latest capture time, and SHALL NOT add them. With no snapshot, it SHALL show a placeholder rather than zero.

#### Scenario: Headline is independent of range

- **WHEN** a user switches the equity-history range between 7, 30, and 90 days
- **THEN** the charts and range metrics update while each account-equity headline stays on that series' latest row and capture time

#### Scenario: Headline names its quote asset

- **WHEN** the latest row for a quote asset is a `BTC` row
- **THEN** the headline shows the equity in `BTC` rather than an unlabelled or `USDT`-labelled figure

#### Scenario: Mixed headline is not summed

- **WHEN** the latest rows include both a `USDT` row and a `BTC` row
- **THEN** the headline shows both labelled values and does not show their sum

#### Scenario: Series latest times differ

- **WHEN** the latest `USDT` row and the latest `BTC` row have different `captured_at` values
- **THEN** the headline shows each asset's own capture time and does not invent a single snapshot time

#### Scenario: No snapshot yet

- **WHEN** the user has no equity snapshots
- **THEN** the headline shows a placeholder and does not display zero as account equity

#### Scenario: Latest snapshot is private

- **WHEN** a user opens the dashboard
- **THEN** the headline reflects only that user's latest equity rows
