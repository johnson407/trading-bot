# Spec Delta

## ADDED Requirements

### Requirement: Symbol change invalidates price-dependent setup values

When the selected symbol changes, the setup flow SHALL NOT carry a center price, absolute spacing, order quantity, trailing distance, or minimum or maximum spacing from the previous symbol into the new symbol. It SHALL replace those values with symbol-relative defaults or values derived from the new symbol's market data before preview or save. Arithmetic spacing and absolute distances SHALL scale by the new-to-old center-price ratio; geometric spacing fractions SHALL remain unchanged.

#### Scenario: Switch from BTC/USDT to BNB/BTC

- **WHEN** a user changes the symbol from `BTC/USDT` to `BNB/BTC` with arithmetic spacing
- **THEN** the center price is cleared or replaced with the BNB/BTC market price, and the absolute spacing value `100` and the order quantity `0.001` are not retained

#### Scenario: Keep a geometric spacing fraction

- **WHEN** the symbol changes while the form uses geometric spacing with a `0.4` percent fraction
- **THEN** the fraction stays `0.4` percent, while the center and absolute distances are re-anchored to the new market

#### Scenario: Derive values for the new symbol

- **WHEN** the new symbol's market price and precision are available
- **THEN** the center price uses that price and the order quantity is derived from capital, level count, and the new center price

#### Scenario: Stale geometry cannot be submitted

- **WHEN** the symbol has changed but the form still holds price-dependent values from the previous symbol
- **THEN** preview and save use only the new symbol's re-anchored values, and the stale values are never sent to the plan evaluator

#### Scenario: No fixed pair default

- **WHEN** the create form opens for the first time or after a symbol change without market data
- **THEN** price-dependent fields are empty and `50000`/`100` appear only as placeholders, never as submitted values

## MODIFIED Requirements

### Requirement: Market data anchoring

The system SHALL let a user request the latest market price, price precision, amount precision, minimum amount, and minimum notional for the selected exchange and symbol, and SHALL apply that price as the center price when requested or when the symbol changes. When the request fails, the setup flow SHALL clear the stale center and price-dependent values so they cannot be submitted, remain usable with manually entered values, and report that market data is unavailable.

#### Scenario: Anchor to the current price

- **WHEN** a user requests the current market price and the exchange returns one
- **THEN** the center price is set to that price and the preview is recalculated

#### Scenario: Symbol change anchors automatically

- **WHEN** the user selects a different symbol for which market data is available
- **THEN** the center price is replaced with that symbol's latest price and the preview is recalculated

#### Scenario: Exchange unavailable

- **WHEN** the market data request fails for the selected symbol
- **THEN** the previous symbol's center price and derived values are cleared, the form shows that market data is unavailable, and it remains submittable only after the user enters a center price manually

#### Scenario: Initial market fetch fails

- **WHEN** the create form's initial market-data fetch fails
- **THEN** the center and other price-dependent fields stay empty, the placeholders are not submitted, and preview or save is blocked until the user supplies a center price

#### Scenario: Market precision reaches the preview

- **WHEN** market data reports price precision and amount precision for `BNB/BTC`
- **THEN** the preview and save evaluation use those precisions for the new symbol
