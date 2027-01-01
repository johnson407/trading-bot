# Spec Delta

## MODIFIED Requirements

### Requirement: Take-profit quantity after a buy fill

A sell placed after a buy fill SHALL use the filled quantity as the strategy intent. In live mode, placement SHALL further cap the submitted quantity to free base after fees and reserved sells, floored to the venue amount step. It SHALL NOT use an increased quantity the strategy has reserved for future entry orders.

#### Scenario: Take-profit sell uses the filled quantity

- **WHEN** a buy fills for a quantity and the strategy has increased its size for future entries
- **THEN** the sell at the adjacent higher level uses the filled quantity, not the increased future size

#### Scenario: Live take-profit sell is capped to free base after fees

- **WHEN** a live buy fills for `0.0002 BTC` with a base-asset fee of `0.0000002 BTC` and the venue amount step requires rounding down
- **THEN** the adjacent sell intent remains based on the filled quantity, but the submitted live quantity is capped to the free base after the fee and rounded down to the venue amount step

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
