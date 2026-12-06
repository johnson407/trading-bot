# Spec Delta

## MODIFIED Requirements

### Requirement: Advisory warnings

The system SHALL return non-blocking warnings for setups that are valid but unlikely to behave as intended, including when the order count exceeds the effective maximum open orders, when buy-side notional exceeds the effective maximum position notional, when the center price differs from the latest market price beyond the advisory band but below the off-scale threshold, and when sell orders cannot be funded because the bot has no base inventory. Warnings SHALL NOT prevent creation.

#### Scenario: Exceeding a risk limit warns

- **WHEN** a setup's buy notional exceeds the user's effective maximum position notional
- **THEN** the setup shows a warning naming the limit and no error blocks creation

#### Scenario: Warn about unfunded sells

- **WHEN** a new bot starts with zero base inventory
- **THEN** the setup warns that sell levels remain deferred until buys fill

#### Scenario: Center price beyond the advisory band warns

- **WHEN** the center price differs from the latest market price by more than the advisory band and less than the off-scale threshold
- **THEN** the setup shows a center-price warning and the warning does not block creation

#### Scenario: Off-scale center does not also warn

- **WHEN** the center price is off scale and the setup is rejected
- **THEN** the advisory band warning is not returned for the same field

#### Scenario: Warning does not block save

- **WHEN** a user submits a setup that produced only warnings
- **THEN** the bot is created and the warnings are shown on the setup page

## ADDED Requirements

### Requirement: Off-scale center price rejection

When the latest market price is known, the system SHALL reject a setup whose center price is at least the off-scale ratio above or below that market price. It SHALL apply to preview and creation, and to update unless the submitted center equals the stored center. When market data is unavailable the check SHALL NOT run.

#### Scenario: Reject a USDT-scale center on a BTC-quoted pair

- **WHEN** a user submits `BNB/BTC` with a center price of `50000` while the latest market price is `0.009897`
- **THEN** preview and save reject the setup on `center_price` with the ratio and the quote-asset hint, and no bot is created or changed

#### Scenario: Reject a decimal-place error

- **WHEN** a user submits a center price of `0.5` while the latest market price is `0.009897`
- **THEN** save rejects the setup because the center price is more than the off-scale ratio above the market

#### Scenario: Accept a center inside the scale band

- **WHEN** the center price is within the off-scale ratio of the latest market price, even outside the advisory band
- **THEN** the setup is accepted and any advisory warning does not block save

#### Scenario: Unchanged center on an unrelated edit is not blocked

- **WHEN** a user edits only the name, fee rate, or tick interval of an existing bot whose stored center price is now off scale
- **THEN** the existing advisory applies and the off-scale rejection does not block the edit

#### Scenario: Edit preview shows the advisory, not the rejection

- **WHEN** a user previews an edit that leaves the stored off-scale center unchanged
- **THEN** the preview returns the `plan.center_price_band` advisory and no `plan.center_price_scale` error

#### Scenario: Changed center on an update is rejected

- **WHEN** an update changes the center price to a value at least the off-scale ratio from the latest market price
- **THEN** the update is rejected on `center_price` and no bot change is saved

#### Scenario: Cold save cache resolves market data for the check

- **WHEN** a create or center-changing update arrives without a warm preview cache
- **THEN** the system resolves market data once for the scale check and rejects an off-scale center

#### Scenario: Missing market data skips the scale check

- **WHEN** market data cannot be fetched and the user supplies a center price manually
- **THEN** the scale rejection does not run and the setup can still be saved

#### Scenario: Source-backed off-scale center is rejected

- **WHEN** a bot is created from a backtest run whose snapshot center is off scale from the current market
- **THEN** creation is rejected on `center_price` and no bot is created
