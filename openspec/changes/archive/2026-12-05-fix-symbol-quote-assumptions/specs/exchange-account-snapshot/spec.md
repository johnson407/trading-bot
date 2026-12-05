# Spec Delta

## MODIFIED Requirements

### Requirement: Live-mode capital prefill

Capital prefill SHALL apply only when creating a live bot. It SHALL use the selected symbol's quote asset free balance and compute `max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote)`. It SHALL display the result at the quote asset's amount precision and submit the exact raw amount. Paper and backtest-derived capital SHALL NOT use exchange balance. Missing or non-positive balance SHALL keep the current value. User-edited or source-run capital SHALL not be overwritten.

#### Scenario: Live prefill applies the reserve

- **WHEN** live creation has `1000` free `USDT`, a 2 percent reserve, and a zero absolute floor
- **THEN** the displayed prefill is `980.00` and the submitted value preserves the exact computed amount

#### Scenario: BTC-quoted prefill keeps its precision

- **WHEN** live creation for `BNB/BTC` has `0.05` free `BTC`, a 2 percent reserve, and a zero absolute floor
- **THEN** the displayed prefill is `0.049` and the submitted value preserves the exact computed amount

#### Scenario: Tiny BTC-quoted prefill is not zero

- **WHEN** the computed prefill is `0.004923` BTC
- **THEN** the field shows `0.004923` rather than `0.00`

#### Scenario: Paper creation is not seeded from the exchange

- **WHEN** the user creates a paper bot while balances are available
- **THEN** capital keeps its normal or source-derived value and is not replaced by the exchange balance

#### Scenario: Switching from live to paper restores untouched capital

- **WHEN** the user receives a live prefill, leaves it untouched, and switches to paper
- **THEN** the previous paper or source-derived capital is restored and a user-edited value is never reverted

#### Scenario: Missing quote balance leaves capital unchanged

- **WHEN** the snapshot has no free balance for the selected symbol's quote asset, or the amount is not positive
- **THEN** the current capital value is kept and the UI states that no usable free quote balance is available

#### Scenario: User-edited or source-derived capital is preserved

- **WHEN** the user has edited capital or creation comes from a backtest source
- **THEN** snapshot prefill does not overwrite that value

#### Scenario: Display and submit preserve precision

- **WHEN** the prefill is displayed
- **THEN** it uses the quote-aware monetary formatter with the quote asset's amount precision and submits the untouched raw value rather than the rounded display value
