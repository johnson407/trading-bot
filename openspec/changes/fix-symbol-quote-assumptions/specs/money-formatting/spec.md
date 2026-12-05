# Spec Delta

## REMOVED Requirements

### Requirement: Monetary amounts use two decimal places

**Reason**: Always rendering two decimals destroys the meaning of prices, fees, profit, and balances quoted in a crypto asset such as BTC. A `BNB/BTC` price near `0.008` is shown as `0.01`, and a fee or profit of `0.000042` is shown as `0.00`.

**Migration**: Use the quote-aware monetary formatter for every monetary value and pass the value's quote asset plus the relevant price or amount precision. The quote option is required; there is no implicit `USDT` default. Existing USD-like quotes continue to render two decimals, with non-zero dust below `0.01` shown as `<0.01`.

### Requirement: Editable monetary fields are prefilled at display precision

**Reason**: A two-decimal prefill hides small crypto-quoted balances and capital amounts, so the user cannot see or edit the value that will be submitted.

**Migration**: Prefill each editable monetary field with the same quote-aware presentation used by read-only views, while still submitting the exact raw stored or computed amount when the field is untouched.

## ADDED Requirements

### Requirement: Price precision follows the market

Prices SHALL use the market's price precision when known, otherwise a bounded adaptive rule with up to eight fractional digits. A non-zero price SHALL NOT be rounded to zero; when needed, the representation SHALL extend to the minimum precision that preserves it.

#### Scenario: Render a BTC-quoted price

- **WHEN** a stored `BNB/BTC` price is `0.00796500` and the market price precision is available
- **THEN** the interface shows a value at that precision, such as `0.007965`, rather than `0.01`

#### Scenario: Preserve a very small price

- **WHEN** a price is `0.00000001` and the market price precision is coarser
- **THEN** the interface shows `0.00000001` rather than zero

#### Scenario: Price precision is unknown

- **WHEN** no market price precision is available for a non-USD quote asset
- **THEN** the interface uses the bounded adaptive rule instead of falling back to two decimals

### Requirement: Amount precision follows the quote asset

Balances, fees, profit and loss, inventory, capital, and equity SHALL use the quote asset's amount precision, or the greater of amount and price precision when only price precision is known. A non-zero amount SHALL extend up to the 16-decimal storage precision if it would otherwise round to zero. USD-like amounts SHALL render two decimals, with non-zero dust below `0.01` shown as `<0.01`. Other assets SHALL render enough fractional digits to keep the value meaningful.

#### Scenario: Render a USD-like amount

- **WHEN** a stored amount is `500.00000000` in a USD-like quote asset
- **THEN** the interface shows `500.00`

#### Scenario: Render USD-like dust without collapsing it to zero

- **WHEN** a stored non-zero amount is `0.00100000` in a USD-like quote asset
- **THEN** the interface shows `<0.01`, not `0.00`

#### Scenario: Render BTC-quoted profit

- **WHEN** realized profit is `0.00004200` BTC
- **THEN** the interface shows `0.000042` rather than `0.00`

#### Scenario: Render a BTC-quoted fee

- **WHEN** a fee is `0.00000080` BTC
- **THEN** the interface shows `0.0000008` rather than `0.00`

#### Scenario: Preserve a value below the usual amount precision

- **WHEN** a fee is `0.00000001` BTC and the market amount precision is coarser
- **THEN** the interface extends the representation to `0.00000001` rather than rounding to zero

#### Scenario: Amount precision is unknown

- **WHEN** no market amount precision is available for a non-USD quote asset
- **THEN** the interface uses a bounded adaptive rule that preserves the value's significant digits and does not fall back to two decimals

### Requirement: Monetary values never collapse to zero or scientific notation

A non-zero monetary amount SHALL NOT be displayed as zero, except a USD-like amount below `0.01`, which SHALL be displayed as `<0.01`. A monetary value SHALL be displayed in plain decimal notation, with a leading sign for negative values and no exponent, and zero SHALL be displayed without a negative sign.

#### Scenario: Keep a tiny non-zero amount visible

- **WHEN** a stored amount is `0.00000001` in a crypto quote asset
- **THEN** the interface shows `0.00000001` and not `0.00`

#### Scenario: USD-like dust is not zero

- **WHEN** a stored amount is `0.001` in a USD-like quote asset
- **THEN** the interface shows `<0.01` and not `0.00`

#### Scenario: Large amount is not scientific

- **WHEN** a stored amount is `1000000000`
- **THEN** the interface shows a plain decimal value and not `1e9` or `1.0E+9`

#### Scenario: Signed zero is normalized

- **WHEN** a stored amount is `-0.0000000000000000`
- **THEN** the interface shows zero without a minus sign

#### Scenario: Negative profit keeps its sign

- **WHEN** a profit-and-loss amount is `-0.000042` BTC
- **THEN** the interface shows a negative value and the sign is independent of any color styling

### Requirement: Editable monetary fields preserve quote precision

A form field that edits a monetary amount SHALL be prefilled with the same quote-aware presentation used in read-only views for that field's quote asset. Saving an unchanged field SHALL preserve the exact stored or computed amount rather than the rounded display value.

#### Scenario: Prefill a small BTC capital amount

- **WHEN** a live `BNB/BTC` prefill computes `0.00492300` BTC with no user edit
- **THEN** the field shows `0.004923` and the submitted capital preserves the exact computed amount

#### Scenario: Prefill a USD-like capital amount

- **WHEN** a bot has a stored capital allocation of `1000.0000000000000000` in USDT
- **THEN** the capital allocation field shows `1000.00`

#### Scenario: Open a per-bot risk-limit form for a BNB/BTC bot

- **WHEN** a per-bot override is stored as `0.2500000000000000` BTC
- **THEN** the maximum position notional field shows `0.25` rather than `0.00`

#### Scenario: Save without editing

- **WHEN** a user saves a prefilled monetary field without changing it
- **THEN** the stored amount is unchanged

## MODIFIED Requirements

### Requirement: Formatting is consistent across monetary surfaces

The dashboard, bot list, bot detail, bot create and edit forms, risk-limit form, backtest list, backtest detail, backtest comparison, and sweep detail SHALL apply the same quote-aware monetary presentation rule to every monetary value they show or prefill, using each value's quote asset.

#### Scenario: Compare the same amount on two pages

- **WHEN** the same stored amount and quote asset appear on a list page and a detail page
- **THEN** both pages show the same representation

#### Scenario: Compare plan and order prices

- **WHEN** a `BNB/BTC` plan level and its open order have the same price
- **THEN** the plan preview and the order table show the same price precision

#### Scenario: Display a monetary value with sign

- **WHEN** a page shows a positive or negative profit-and-loss amount
- **THEN** the amount uses the quote-aware precision and retains its sign independent of any color styling
