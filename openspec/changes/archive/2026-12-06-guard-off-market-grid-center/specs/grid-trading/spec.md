# Spec Delta

## MODIFIED Requirements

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

## ADDED Requirements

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
