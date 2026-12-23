# Spec Delta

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

- **WHEN** a paper strategy requests a sell larger than the base inventory not reserved by open sells
- **THEN** the sell is not placed, the decision is reported as `risk.insufficient_inventory`, and no risk event is recorded for the expected deferral

#### Scenario: Serialize concurrent sell reservations

- **WHEN** two ticks attempt to sell against the same unreserved base inventory at the same time
- **THEN** only one order is created and the other intent is deferred

### Requirement: Live fill fees

Live fills SHALL record fee and fee asset from the venue trade, applying each trade once. Unreported fees fall back to the bot's fee rate; explicit zero stays zero; negative fees are rebates. A base-asset fee SHALL reduce base inventory (buys receive net base; sells dispose quantity plus fee), reduce realized P&L at fill price on buys and average-entry cost on sells, and increase fees paid at fill price. Quote fees keep existing behavior. Third-asset fees SHALL be recorded only.

#### Scenario: Record an exchange fee

- **WHEN** a live fill is synchronized and the exchange reports a fee in the quote asset
- **THEN** the fill stores that fee and realized profit and loss reflects it

#### Scenario: Fall back to the configured rate

- **WHEN** a live fill is synchronized and the venue reports no fee while the bot has a fee rate
- **THEN** the fee is computed from the filled notional and the bot fee rate

#### Scenario: Keep an explicit zero fee

- **WHEN** the exchange reports a fee of zero while the bot has a configured fee rate
- **THEN** the recorded fee is zero and no fallback is applied

#### Scenario: Credit a rebate

- **WHEN** the exchange reports a negative fee
- **THEN** realized profit and loss is increased by the rebate and fees paid is reduced

#### Scenario: Fee denominated in the base asset

- **WHEN** the exchange reports a fee in the base asset
- **THEN** the fill records the fee and its currency, base inventory reflects the fee (buys receive net base; sells dispose quantity plus fee), realized profit and loss is reduced at fill-price value on buys and average-entry cost on sells, and fees paid increases at fill-price value

#### Scenario: Fee denominated in a third asset

- **WHEN** the exchange reports a fee in an asset other than the base or quote asset
- **THEN** the fill records the fee and its currency, and base inventory, quote inventory, realized profit and loss, and fees paid are unchanged

## ADDED Requirements

### Requirement: Live sell quantity bounds

A live sell SHALL be capped to the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch, floored to venue step, and skipped below minimums; unreadable venue balance defers sells without submitting a sell.

#### Scenario: Cap an oversized live sell

- **WHEN** a live sell intent exceeds the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch
- **THEN** the submitted quantity is capped down to that bound and floored to the venue amount step instead of submitting the full intent

#### Scenario: Skip a live sell below venue minimums

- **WHEN** a capped live sell quantity falls below the venue minimum amount or notional
- **THEN** no sell is submitted and no rejected order is created

#### Scenario: Unreadable venue balance defers sells

- **WHEN** the live placement pass cannot read the venue free base balance
- **THEN** no sell is submitted in that pass
