# grid-trading Specification

## Purpose

Defines the grid lifecycle and trading ledger: how levels are created, how orders and fills move through the system, how inventory and profit are accounted for, and how a bot starts, pauses, and stops.

## Requirements

### Requirement: Grid creation

A bot SHALL create a grid around a configured center price with a configured number of levels above and below. Grid creation SHALL reject a center price, level count, or spacing that is missing or non-positive, and SHALL reject a grid whose levels would produce a non-positive price.

#### Scenario: Create a valid grid

- **WHEN** a bot is started with a positive center price, a positive level count, and positive spacing
- **THEN** the system creates that many buy levels below the center and sell levels above the center

#### Scenario: Reject an invalid grid

- **WHEN** any required grid parameter is missing or non-positive, or a level price would be zero or negative
- **THEN** the bot does not start and reports which parameter is invalid

### Requirement: Order placement per level

The system SHALL maintain at most one open order per grid level and SHALL place limit orders at configured levels using the strategy's side and size. An order placed after a fill SHALL use the side opposite the fill, even when that differs from the level's configured side. A level with an open order SHALL NOT receive a duplicate. When capital or the open-order limit is short, intents nearest the current market price SHALL be considered first, breaking ties by lower price.

#### Scenario: First order at a level

- **WHEN** a grid level has no open order and the bot is running
- **THEN** the system places one limit order at that level

#### Scenario: No duplicate order

- **WHEN** a grid level already has an open order
- **THEN** the system does not place another order at that level

#### Scenario: Post-fill order may differ from the plan side

- **WHEN** a buy fills and the adjacent higher level is configured as a buy level
- **THEN** the system places a sell order at that level

#### Scenario: Nearest orders win when the limit is short

- **WHEN** the open-order limit or available capital cannot fund every intent
- **THEN** the intents closest to the market price are placed first, regardless of side

#### Scenario: Crossed intent is not placed

- **WHEN** a level's limit intent is already marketable at the current market price
- **THEN** the system skips it under the crossed-intent rule and places no order for that level

### Requirement: Fill handling

When an order fills, the system SHALL record the fill, close the order, update inventory, and place an order on the side opposite the fill at the adjacent level defined by the strategy. The adjacent level's configured side SHALL NOT determine the order side. A fill that was already recorded SHALL be ignored without changing inventory or creating another order. If the post-fill intent is already crossed, the crossed-intent rule SHALL apply and no order SHALL be placed.

#### Scenario: Buy fill places a sell order

- **WHEN** a buy limit order fills at a grid level
- **THEN** the system records the fill, increases base inventory, and places a sell order at the next level above

#### Scenario: Sell fill places a buy order

- **WHEN** a sell limit order fills at a grid level
- **THEN** the system records the fill, decreases base inventory, and places a buy order at the next level below

#### Scenario: Buy fill at an outer level places a sell order

- **WHEN** a buy fills at a level whose adjacent higher level is configured as a buy level
- **THEN** the system places a sell order at that adjacent higher level, not another buy

#### Scenario: Sell fill at an outer level places a buy order

- **WHEN** a sell fills at a level whose adjacent lower level is configured as a sell level
- **THEN** the system places a buy order at that adjacent lower level, not another sell

#### Scenario: Crossed post-fill intent is skipped

- **WHEN** the opposite-side intent after a fill is already marketable at the current market price
- **THEN** the system records the fill but places no post-fill order

#### Scenario: Duplicate fill is ignored

- **WHEN** the system receives a fill notification whose exchange identifier matches an already recorded fill
- **THEN** the duplicate is ignored and inventory and open orders are unchanged

### Requirement: Crossed limit intents are not placed

Per-level placement SHALL skip a limit intent already crossed by the current market price: a buy at or above the market, or a sell at or below it. The engine SHALL count skipped intents in the tick completion record and record one aggregated `order.crossed_level` warning per tick with the count and sample levels. A skipped intent SHALL be re-evaluated later. Matching of an already-resting order that later becomes crossed SHALL NOT change.

#### Scenario: Moderately off-center buy ladder is not filled at market

- **WHEN** an initialized grid's buy levels sit near `0.0198` while the market price is `0.009897`
- **THEN** the engine skips the crossed buy intents, places no fill at market, and records one aggregated crossed-level warning for the tick

#### Scenario: Crossed sell intent is skipped

- **WHEN** a sell intent's limit is at or below the current market price
- **THEN** the engine skips that sell intent and does not place it as a marketable sell

#### Scenario: Resting order still fills when the market crosses it

- **WHEN** an order was placed when it was not crossed and the market later moves through its limit
- **THEN** the existing fill rule applies and the order fills at the better of its limit and the observed price

#### Scenario: Skipped intent is retried on a later tick

- **WHEN** the market moves so a previously skipped intent is no longer crossed
- **THEN** the engine places that intent on a later tick if its level still has no open order

#### Scenario: Live venue receives no crossed order

- **WHEN** a live bot's intent is already crossed by the market at placement time
- **THEN** the engine sends no order to the exchange and records the same aggregated crossed-level warning

### Requirement: Take-profit quantity after a buy fill

A sell placed after a buy fill SHALL use the filled quantity as the strategy intent. In live mode, placement SHALL further cap the submitted quantity to free base after fees and reserved sells, floored to the venue amount step. It SHALL NOT use an increased quantity the strategy has reserved for future entry orders.

#### Scenario: Take-profit sell uses the filled quantity

- **WHEN** a buy fills for a quantity and the strategy has increased its size for future entries
- **THEN** the sell at the adjacent higher level uses the filled quantity, not the increased future size

#### Scenario: Live take-profit sell is capped to free base after fees

- **WHEN** a live buy fills for `0.0002 BTC` with a base-asset fee of `0.0000002 BTC` and the venue amount step requires rounding down
- **THEN** the adjacent sell intent remains based on the filled quantity, but the submitted live quantity is capped to the free base after the fee and rounded down to the venue amount step

### Requirement: Level re-arming after fills

A filled grid level SHALL be identified and disarmed by its plan-level price, independent of venue price rounding or decimal formatting. It SHALL be re-armed only when the order at its paired adjacent price fills on the side opposite the original fill. A same-side fill at another level SHALL NOT re-arm it. Re-arming SHALL NOT create a duplicate order for a level that already has an open order.

#### Scenario: Paired opposite fill re-arms the original level

- **WHEN** a buy fills at a level and the paired sell at the adjacent higher price later fills
- **THEN** the original buy level is re-armed and may receive a new buy order

#### Scenario: Same-side fill does not re-arm the original level

- **WHEN** a second buy fills at a level above the first buy level, at the first level's paired price
- **THEN** the first buy level stays disarmed and no new buy is placed there

#### Scenario: Multiple same-side fills in one tick

- **WHEN** the live runtime fills all six buy levels in one tick before placing post-fill orders, with no base inventory
- **THEN** each filled buy places its opposite sell at its own adjacent level (50, 60, 70, 80, 90, and 110 for a center of 100 and 10 spacing), all six buy levels stay disarmed, and the next tick places no buys above the market

#### Scenario: Re-arm does not duplicate an existing order

- **WHEN** a level is re-armed while it already has an open order
- **THEN** no additional order is placed at that level

#### Scenario: Filled level stays disarmed under venue price rounding

- **WHEN** a live order fills at a venue-rounded price while the grid level price has plan precision and no open order remains at that level
- **THEN** the plan-level level stays disarmed and the next tick emits no replacement order for it

#### Scenario: Paired opposite fill re-arms under venue price rounding

- **WHEN** a disarmed level records its paired plan-level price and the opposite-side fill at that paired level arrives with a venue-rounded order price
- **THEN** the original level is re-armed

#### Scenario: Legacy rounded disarm entry is normalized before evaluation

- **WHEN** a live bot loads a persisted disarm key or paired price that equals the venue-rounded form of exactly one current plan-level price
- **THEN** the entry is rewritten to that canonical plan-level price before pending fills are applied, disarmed levels are pruned, or the strategy is evaluated on that tick; the state is persisted once even when no fill or strategy decision changes it, and subsequent ticks are idempotent

#### Scenario: Ambiguous legacy entry keeps every candidate level disarmed

- **WHEN** a persisted disarm key matches more than one current plan-level price
- **THEN** every matching plan-level price is recorded as disarmed with the original entry's side before applying fills or evaluating the strategy, and no matching level is silently re-armed

#### Scenario: Ambiguous legacy pair stays disarmed through pruning

- **WHEN** a persisted paired price matches more than one current plan-level price
- **THEN** the paired price is cleared so neither a paired fill nor ladder pruning or recentering re-arms the original level, and the entry remains disarmed until a grid rebuild or strategy reset

#### Scenario: Unmatched legacy entry is left unchanged

- **WHEN** a persisted disarm key or paired price matches no current plan-level price
- **THEN** the entry is left unchanged and no current level is mapped to it

### Requirement: Unfilled paired orders

If the order at a filled level's paired adjacent price is canceled or is never placed, the level SHALL remain disarmed until the strategy state is reset, the pairing is reconciled, or a ladder recalculation removes the paired price. The system SHALL NOT place a new order at that level solely because it has no open order. Inventory held after a canceled take-profit SHALL remain available to native sell levels rather than being auto-sold by a replacement order.

#### Scenario: Canceled paired order leaves the level disarmed

- **WHEN** the order at a filled level's paired adjacent price is canceled before it fills
- **THEN** the original level remains disarmed and receives no replacement order

#### Scenario: Reset reconciles the pairing

- **WHEN** the strategy state is reset after a paired order was canceled
- **THEN** the disarm state is cleared and normal ladder placement resumes

#### Scenario: Inventory exits through native levels

- **WHEN** inventory remains after its take-profit order is canceled
- **THEN** it can be sold by an armed native sell level and is not automatically re-offered at a loss

### Requirement: Operator-disarmed level remains unplaced

Notwithstanding per-level placement, a grid level carrying the operator-disarm marker SHALL NOT receive a replacement order on later ticks until the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset. Pause, stop, kill-switch, reconcile cleanup, strategy, grid-replacement, and exchange-side cancellations SHALL NOT set the marker.

#### Scenario: Next tick does not replace the canceled order

- **WHEN** an operator cancels a resting grid order and the bot ticks again
- **THEN** no new order is placed at that grid level

#### Scenario: Repeated ticks keep the level unplaced

- **WHEN** several ticks run after the operator cancellation
- **THEN** the level remains operator-disarmed and no replacement order is created

#### Scenario: Non-operator cancellations do not disarm the level

- **WHEN** a pause, stop, kill switch, reconcile cleanup, strategy cancel, grid replacement, or exchange-side cancellation cancels a grid order
- **THEN** the operator-disarm marker is not set and normal placement may replace the order on a later tick

#### Scenario: Plain stop and start preserves the operator cancel

- **WHEN** a bot with an operator-disarmed level is stopped and started without a grid rebuild, a running-paper reconcile, or a strategy reset
- **THEN** the level remains operator-disarmed and receives no replacement order

#### Scenario: Paired fill does not override an operator cancel

- **WHEN** a fill at a level paired with an operator-canceled level would otherwise re-arm a level carrying the operator marker
- **THEN** the marker still prevents placement until the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset

#### Scenario: Rebuild, paper reconcile, or reset re-arms the level

- **WHEN** the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset
- **THEN** the operator-disarm marker is cleared and the new or existing ladder SHALL be able to place an order at the corresponding price again

#### Scenario: Live order sync does not re-arm the level

- **WHEN** a live bot reconnects or the engine restarts and synchronizes open orders
- **THEN** the operator-disarm marker remains set and no replacement order is created

#### Scenario: Operator cancels a take-profit sell

- **WHEN** an operator cancels the sell placed after a buy fill
- **THEN** the buy level stays disarmed, the canceled sell level remains operator-disarmed, inventory is not auto-sold, and the operator must rebuild or reset the grid (paper bots may instead reconcile) to offer that exit again

### Requirement: Inventory accounting

The system SHALL track base and quote inventory for each bot in that bot's quote asset and SHALL update it on every recorded fill using the filled quantity and price. A fee denominated in the quote asset SHALL reduce quote inventory. A fee denominated in the base asset SHALL reduce base inventory on buys and sells without changing quote inventory. A fee in a third asset SHALL NOT change base or quote inventory. Inventory SHALL NOT become negative as a result of processing a fill.

#### Scenario: Inventory reflects a buy

- **WHEN** a buy order for a quantity at a price fills
- **THEN** base inventory increases by the quantity and quote inventory decreases by the quantity multiplied by the price

#### Scenario: Quote-asset fee reduces quote inventory

- **WHEN** a `BNB/BTC` fill reports a fee in `BTC`
- **THEN** quote inventory decreases by the fee amount in addition to the traded notional

#### Scenario: Base-asset fee leaves quote inventory unchanged

- **WHEN** a fill reports a fee in the pair's base asset
- **THEN** base inventory reflects the fee (buys receive `quantity - fee`; sells dispose `quantity + fee`), quote inventory is unchanged, realized profit and loss decreases at fill-price value on buys and at average-entry cost on sells, and fees paid increases at fill-price value

#### Scenario: Buy fill with base-asset fee receives net base

- **WHEN** a `BTC/USDT` buy fills for `0.0002 BTC` with a `0.0000002 BTC` fee
- **THEN** base inventory increases by `0.0001998 BTC` rather than the gross filled quantity

#### Scenario: Third-asset fee leaves inventories unchanged

- **WHEN** a `BTC/USDT` fill reports a fee in `BNB`
- **THEN** base and quote inventory, realized profit and loss, and fees paid are unchanged by that fee

#### Scenario: Prevent negative inventory

- **WHEN** processing a sell would take base inventory below zero
- **THEN** the system rejects the fill update, records an error, and pauses the bot

### Requirement: Profit and loss

The system SHALL calculate and expose realized profit and loss from completed grid cycles and unrealized profit and loss from open positions valued at the latest known price. Values SHALL be available for each bot and for the current session.

#### Scenario: Realized profit after a completed cycle

- **WHEN** a buy fill is followed by the opposite sell fill for the same quantity
- **THEN** realized profit increases by the sell proceeds minus the buy cost

#### Scenario: Unrealized profit update

- **WHEN** the latest market price changes while a position is open
- **THEN** unrealized profit is recalculated using the new price and the open position

### Requirement: Start, pause, and stop

A bot SHALL support start, pause, and stop from Laravel, executed by the engine. Laravel SHALL write `desired_status` only (not `status` or `last_error`) and publish a command. Pause stops new placements and keeps open orders. Stop cancels open orders and marks the bot stopped. Resume from pause SHALL keep state. The engine SHALL honor `desired_status` if Redis is down. A live stop SHALL use Laravel `CancelBotOrders` if publish fails or the heartbeat is missing or expired.

#### Scenario: Pause a running bot

- **WHEN** a running bot is paused
- **THEN** it stops evaluating ticks and placing new orders while existing orders and state remain intact

#### Scenario: Stop a running bot

- **WHEN** a bot is stopped
- **THEN** the system cancels all remaining open orders and marks the bot stopped

#### Scenario: Resume a paused bot

- **WHEN** a paused bot is resumed
- **THEN** it continues from its persisted state without duplicating existing orders

#### Scenario: Status is honored without Redis

- **WHEN** a bot has been marked paused or stopped in Postgres and the command stream is unavailable
- **THEN** the engine still stops new placements and, for stop, cancels remaining open orders after it next reads that status

#### Scenario: Stop cancels live orders when the engine is unavailable

- **WHEN** a user stops a live bot and the engine heartbeat is missing or expired, or publishing the command fails
- **THEN** Laravel sets desired status to stopped and cancels that bot's open live orders in the same action

### Requirement: Cancellation

The system SHALL cancel open orders when a stop is requested, when a strategy requests a stop, or when a risk limit triggers a pause or stop. Cancellation SHALL be idempotent, and an order that is already filled or canceled SHALL NOT be canceled again.

#### Scenario: Cancel remaining orders

- **WHEN** a stop is requested while the bot has open orders
- **THEN** every open order is canceled and recorded as canceled

#### Scenario: Cancellation is idempotent

- **WHEN** cancellation is requested for an order that is already filled or canceled
- **THEN** the request succeeds without changing the order's recorded outcome

### Requirement: Live grid orders are placed by the engine

For a live grid bot the Go engine SHALL place and cancel the grid's limit orders on the selected exchange, subject to the live gate, risk checks, and client-order-id idempotency defined in exchange-connectivity and risk-controls. Paper grid fills remain simulated and SHALL NOT call a private exchange endpoint.

#### Scenario: Live grid place goes through the engine

- **WHEN** a live grid bot needs to open a level and the live and risk gates allow it
- **THEN** the Go engine places the limit order and records the exchange order identifier on that level

#### Scenario: Paper grid does not use private endpoints

- **WHEN** a paper grid bot opens or fills a level
- **THEN** no private exchange request is sent
