# analytics Specification

## Purpose
Captures and serves account-level equity history so users can evaluate performance and drawdown over time.

## Requirements

### Requirement: Account equity snapshots

The system SHALL capture account equity snapshots at the configured cadence for each user with at least one bot. For each capture bucket and quote asset present, it SHALL persist exactly one row with the capture time, quote asset, bot count, quote value, base value, realized and unrealized profit and loss, fees, and equity. Rows sharing a `captured_at` form one account snapshot. A user SHALL have at most one row per `(capture bucket, quote asset)`, and values SHALL NOT be added across assets.

#### Scenario: Capture a running account

- **WHEN** a capture bucket elapses for a user with bots
- **THEN** the capture writes one row per quote asset present, and the rows share a `captured_at` and form one account snapshot

#### Scenario: Capture a single-quote account

- **WHEN** a capture bucket elapses for a user whose bots all trade in `USDT`
- **THEN** the capture writes one `USDT` row with the combined values of the active and archived bots

#### Scenario: Capture a BTC-quoted bot

- **WHEN** a capture bucket elapses for a `BNB/BTC` bot
- **THEN** the capture writes a `BTC` row and does not label its values as `USDT`

#### Scenario: Capture a mixed-quote account

- **WHEN** a user has one `BTC/USDT` bot and one `BNB/BTC` bot
- **THEN** the capture writes one `USDT` row and one `BTC` row sharing the same `captured_at`, with no combined total across them

#### Scenario: Capture an account whose bots are all archived

- **WHEN** a capture bucket elapses for a user whose every bot is archived
- **THEN** a row is still written for each archived bot's quote asset, with that asset's bot count and values

#### Scenario: Skip a user without bots

- **WHEN** a capture bucket elapses for a user with no active or archived bots
- **THEN** no snapshot row is recorded for that user

#### Scenario: Collapse duplicate captures

- **WHEN** capture runs more than once within the same bucket
- **THEN** each `(capture bucket, quote asset)` row is updated rather than duplicated, and the user still has one snapshot per bucket

#### Scenario: Isolate accounts

- **WHEN** two users have bots
- **THEN** each snapshot row contains only the values of that row's owner

### Requirement: Equity calculation

Within each snapshot row, equity SHALL equal the sum of that quote asset's bots' quote inventory plus their base inventory valued at the current mark price. A bot without a positive mark price SHALL value base inventory at its average entry price, and a bot with neither SHALL contribute only its quote inventory. Archived bots SHALL remain included using their last stored mark price, falling back to average entry price. No row SHALL combine values from a different quote asset.

#### Scenario: Value inventory at the mark

- **WHEN** a bot holds base inventory and has a positive mark price
- **THEN** its base value uses that mark price in the bot's quote asset

#### Scenario: Fall back to average entry

- **WHEN** a bot holds base inventory but has no positive mark price
- **THEN** its base value uses the average entry price

#### Scenario: Count quote-only inventory

- **WHEN** a bot holds no base inventory
- **THEN** its equity contribution is its quote inventory

#### Scenario: Include archived inventory

- **WHEN** an archived bot still holds quote or base inventory
- **THEN** its quote value, base value, realized profit and loss, unrealized profit and loss, and fees remain in that bot's quote-asset row

#### Scenario: Never sum across quote assets

- **WHEN** one bot reports equity in `USDT` and another in `BTC`
- **THEN** the snapshot exposes two rows and does not produce a single additive total

### Requirement: Historical retention

Snapshots SHALL be retained for the configured retention period, defaulting to 90 days. Retention SHALL delete only expired snapshots and SHALL leave fills, inventory ledger entries, risk events, and activity logs untouched.

#### Scenario: Prune expired snapshots

- **WHEN** retention runs and snapshots are older than the configured period
- **THEN** those snapshots are deleted

#### Scenario: Keep recent snapshots

- **WHEN** retention runs and snapshots are within the configured period
- **THEN** those snapshots remain

#### Scenario: Preserve source history

- **WHEN** retention deletes expired snapshots
- **THEN** fills, inventory ledger entries, risk events, and activity logs remain unchanged

### Requirement: Period performance

For a requested range, the system SHALL return snapshot rows grouped by quote asset, ordered by `captured_at` within each series, and calculate period return, peak equity, and maximum drawdown for each quote-asset series independently. When a range contains more than one quote asset, the system SHALL return per-series metrics and SHALL NOT fabricate a combined metric. With fewer than two rows in a series, it SHALL return the available points without performance metrics for that series.

#### Scenario: Calculate range metrics

- **WHEN** a range contains at least two rows in one quote-asset series
- **THEN** the response includes that series' period return, peak equity, and maximum drawdown

#### Scenario: Calculate range metrics for one quote asset

- **WHEN** a range contains at least two rows with only a `USDT` series
- **THEN** the response includes `USDT` period return, peak equity, and maximum drawdown

#### Scenario: Calculate metrics per quote asset

- **WHEN** a range contains both a `USDT` series and a `BTC` series
- **THEN** the response includes separate `USDT` and `BTC` metrics and no combined return or drawdown

#### Scenario: Series have different latest times

- **WHEN** the `USDT` series and the `BTC` series have different latest `captured_at` values
- **THEN** each series reports its own latest point and metrics, and the response does not require a shared capture time

#### Scenario: Handle a single point

- **WHEN** a quote-asset series contains one row in the range
- **THEN** the point is returned and that series' performance metrics are unavailable

#### Scenario: Handle an empty range

- **WHEN** a range contains no snapshot rows
- **THEN** the response reports that history is not yet available

### Requirement: Analytics ownership

Equity history SHALL be scoped to the authenticated owner. Capture and reads SHALL never include another user's bots or snapshots.

#### Scenario: Read only your own history

- **WHEN** a user requests equity history
- **THEN** only snapshots owned by that user are returned

#### Scenario: Capture each account separately

- **WHEN** capture runs for multiple users
- **THEN** each user's snapshot contains only that user's bots

### Requirement: History starts at capture

The system SHALL NOT backfill snapshots from fills or inventory history. Equity history SHALL begin at the first successful capture after deployment.

#### Scenario: Older activity does not create history

- **WHEN** fills exist from before the feature was deployed
- **THEN** no equity snapshot is created for those earlier times

### Requirement: Legacy snapshots are not reinterpreted

Snapshots captured before per-quote recording SHALL be marked as legacy and SHALL NOT be assigned a quote asset, combined with per-quote snapshots, or included in per-quote performance metrics. The system SHALL NOT infer a historical quote asset from current bot state.

#### Scenario: Legacy snapshot is excluded

- **WHEN** equity history contains a snapshot captured before per-quote recording
- **THEN** the snapshot is identified as legacy and does not contribute to a quote-asset series

#### Scenario: No fabricated backfill

- **WHEN** a user opens equity history after the change
- **THEN** no past snapshot is rewritten with a quote asset derived from the bots' current symbols
