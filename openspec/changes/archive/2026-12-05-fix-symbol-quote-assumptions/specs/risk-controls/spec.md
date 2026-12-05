# Spec Delta

## ADDED Requirements

### Requirement: Risk-limit quote-asset labeling

A per-bot risk surface SHALL label the bot's quote asset. The account-scope risk-limit form SHALL state that the numeric value is applied separately in each bot's quote asset and SHALL NOT display a single asset label or convert between assets.

#### Scenario: Show the quote asset on a bot

- **WHEN** a bot's risk summary displays a position or daily-loss limit
- **THEN** it names that bot's quote asset as the asset the numeric value applies to

#### Scenario: Account form stays neutral

- **WHEN** the account-scope risk-limit form displays a position or daily-loss limit
- **THEN** it states that the value is applied separately in each bot's quote asset and does not display a single asset label

#### Scenario: Mixed quote assets remain distinct

- **WHEN** an account has bots quoted in `USDT` and in `BTC`
- **THEN** each bot's risk summary shows the limit in that bot's own quote asset and no limit is converted between the two assets

## MODIFIED Requirements

### Requirement: Per-bot exposure limits

Each bot SHALL enforce a configured maximum position size and maximum number of open orders, independently of strategy behavior and the user interface. The maximum position size SHALL be a notional in the bot's quote asset. Projected position SHALL include the remaining notional of open and pending buys, and a sell SHALL be limited to base inventory not reserved by open sells. Concurrent ticks SHALL NOT reserve the same base inventory.

#### Scenario: Block an order above the position cap

- **WHEN** placing an order would take the bot's position above its configured maximum position size
- **THEN** the order is not placed and a risk event is recorded

#### Scenario: Block an order above the open-order cap

- **WHEN** placing an order would exceed the bot's configured maximum number of open orders
- **THEN** the order is not placed and a risk event is recorded

#### Scenario: Count open buys toward the position cap

- **WHEN** a bot already has open buy orders whose remaining notional plus its inventory would exceed the position cap
- **THEN** an additional buy that would cross the cap is not placed

#### Scenario: Compare notional in the bot's quote asset

- **WHEN** a `BNB/BTC` bot has a maximum position notional of `0.5`
- **THEN** the cap is compared against `0.5` BTC of projected notional and is never treated as `0.5` USDT

#### Scenario: Defer an uncovered sell

- **WHEN** a strategy requests a sell larger than the base inventory not reserved by open sells
- **THEN** the sell is not placed, the decision is reported as `risk.insufficient_inventory`, and no risk event is recorded for the expected deferral

#### Scenario: Serialize concurrent sell reservations

- **WHEN** two ticks attempt to sell against the same unreserved base inventory at the same time
- **THEN** only one order is created and the other intent is deferred

### Requirement: Risk limit configuration

Account-scope risk limits SHALL apply to every bot that does not have an explicit per-bot override. A user SHALL be able to view and update the account limits from the Settings area. Legacy bot-scope rows created automatically for every bot SHALL be removed.

#### Scenario: Apply account limits to a bot without an override

- **WHEN** a bot has no explicit override and an order would exceed the account position or open-order limit
- **THEN** the order is blocked by the account limit

#### Scenario: Update account limits

- **WHEN** a user saves valid account limits from the Settings area
- **THEN** the new limits are stored and applied to every bot without an override

#### Scenario: Reject invalid limits

- **WHEN** a user submits a non-positive position or daily-loss limit, or an out-of-range open-order limit
- **THEN** the form reports validation errors and the stored limits are unchanged
