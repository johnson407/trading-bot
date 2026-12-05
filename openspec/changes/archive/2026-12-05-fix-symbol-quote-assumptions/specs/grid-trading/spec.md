# Spec Delta

## MODIFIED Requirements

### Requirement: Inventory accounting

The system SHALL track base and quote inventory for each bot in that bot's quote asset and SHALL update it on every recorded fill using the filled quantity and price. A fee denominated in the quote asset SHALL also reduce quote inventory. A fee in the base asset or a third asset SHALL NOT change quote inventory. Inventory SHALL NOT become negative as a result of processing a fill.

#### Scenario: Inventory reflects a buy

- **WHEN** a buy order for a quantity at a price fills
- **THEN** base inventory increases by the quantity and quote inventory decreases by the quantity multiplied by the price

#### Scenario: Quote-asset fee reduces quote inventory

- **WHEN** a `BNB/BTC` fill reports a fee in `BTC`
- **THEN** quote inventory decreases by the fee amount in addition to the traded notional

#### Scenario: Base-asset fee leaves quote inventory unchanged

- **WHEN** a `BNB/BTC` fill reports a fee in `BNB`
- **THEN** base quantity, quote inventory, realized profit and loss, and fees paid are unchanged by that fee

#### Scenario: Prevent negative inventory

- **WHEN** processing a sell would take base inventory below zero
- **THEN** the system rejects the fill update, records an error, and pauses the bot
