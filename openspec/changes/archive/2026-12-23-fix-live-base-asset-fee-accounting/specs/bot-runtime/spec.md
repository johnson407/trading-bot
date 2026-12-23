# Spec Delta

## MODIFIED Requirements

### Requirement: Queued and idempotent work

Tick evaluation, order placement, order synchronization, and backtest execution SHALL run in the engine. Re-delivery of the same command or the same placement intent SHALL NOT create duplicate orders, duplicate fills, or duplicate inventory changes. Observing the same venue trade identifier again during order synchronization SHALL NOT create a duplicate fill or inventory change.

#### Scenario: Duplicate job delivery

- **WHEN** the command stream delivers the same start, placement, or cancel command twice
- **THEN** the second delivery makes no change and no duplicate order exists

#### Scenario: Queue backlog

- **WHEN** engine work for a bot is delayed
- **THEN** the bot continues from its last persisted state without skipping inventory or order updates

#### Scenario: Re-delivered venue trade

- **WHEN** live order synchronization observes a venue trade identifier that was already persisted
- **THEN** the duplicate trade is ignored and inventory does not change

### Requirement: Restart recovery

On engine start the system SHALL resume bots that were running and reload their persisted strategy state. For live bots the engine SHALL reconcile local open orders with the exchange before processing new ticks, and SHALL also reconcile those orders periodically while it is running. Paper bots SHALL reconcile locally and SHALL NOT make private exchange calls. The Laravel scheduler SHALL NOT be responsible for pre-dispatch reconciliation after cutover.

#### Scenario: Resume a running bot

- **WHEN** the engine process starts and a bot was running before shutdown
- **THEN** the bot resumes from persisted state and continues processing ticks

#### Scenario: Reconcile open orders

- **WHEN** a resumed live bot has locally open orders
- **THEN** the system confirms each order's status with the exchange, applies partial fills to inventory while leaving the remainder open, and updates or removes orders that are fully filled or canceled

#### Scenario: Reconcile before scheduling

- **WHEN** the engine container starts with running live bots
- **THEN** those bots' open orders are reconciled before new ticks are evaluated

#### Scenario: Periodic reconcile

- **WHEN** a live bot has been running and the order-sync interval elapses
- **THEN** the engine confirms open orders with the exchange again and updates local state to match

#### Scenario: Paper reconcile stays local

- **WHEN** a paper bot is resumed or reaches a sync interval
- **THEN** it reconciles from local state and no private exchange request is sent

#### Scenario: Partial fill is applied

- **WHEN** reconcile sees a live order as partially filled
- **THEN** inventory is updated for the filled quantity, the remainder stays open, and no invented fill is recorded

#### Scenario: Reconcile uses venue trade fees

- **WHEN** reconcile sees a live order fill whose venue trade record reports commission in the base asset
- **THEN** the fill records the venue trade identifier, fee amount, and fee asset, and base inventory reflects the fee (net base on buys; quantity plus fee on sells)

#### Scenario: Reconcile respects rate limits

- **WHEN** a live reconcile request is rejected as rate limited
- **THEN** the engine backs off and does not immediately retry that request

### Requirement: Engine-owned live placement

Live order placement SHALL run in the Go engine when `TRADING_LIVE_ENABLED` is true; a closed gate SHALL pause or refuse a live bot and SHALL NOT run it as paper. A live sell SHALL be capped to the lesser of local unreserved base after fees and venue free base minus earlier batch sells, floored to venue step, and skipped below minimums; unreadable venue balance defers sells. An insufficient-balance rejection SHALL mark the order rejected and pause safely with no phantom open order.

#### Scenario: Engine places live orders

- **WHEN** a live bot is running, `TRADING_LIVE_ENABLED` is true, and risk gates allow a limit order
- **THEN** the Go engine places the order on the selected exchange and records the result

#### Scenario: Closed gate does not fall back to paper

- **WHEN** a live bot is running or is started and `TRADING_LIVE_ENABLED` is false
- **THEN** the engine does not place live orders and does not convert the bot to paper mode

#### Scenario: Live sell is capped to free base

- **WHEN** a live sell intent is larger than the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the same placement batch
- **THEN** the engine places only the capped quantity floored to the venue amount step, or places nothing when it is below venue minimums

#### Scenario: Unreadable venue balance defers live sells

- **WHEN** the venue free base balance cannot be read during live placement
- **THEN** the engine submits no sell order

#### Scenario: Insufficient-balance rejection pauses safely

- **WHEN** the venue rejects a live sell for insufficient balance
- **THEN** the order is recorded as rejected, critical live-order rejection and failure-threshold events are recorded, the bot pauses with open orders canceled, and no phantom open order remains
