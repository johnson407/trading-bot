# Spec Delta

## ADDED Requirements

### Requirement: Capital is quote-asset scoped

Capital allocation SHALL be denominated in the selected symbol's quote asset and SHALL NOT cross a quote-asset change. On a same-quote change, an untouched or typed amount SHALL remain and the new viability floor SHALL be enforced as a rejection on `capital_allocation`, not by rewriting the amount. On a quote change, untouched capital SHALL be re-derived and typed capital cleared with the required minimum shown.

#### Scenario: Keep capital across a same-quote symbol change

- **WHEN** a user switches from `BTC/USDT` to `ETH/USDT` with untouched capital of `1000`
- **THEN** capital remains `1000` because both symbols are quoted in `USDT`

#### Scenario: Keep an auto-derived amount across a same-quote symbol change

- **WHEN** an untouched policy-supplied USDT amount is `1000` and the user switches from `BTC/USDT` to `ETH/USDT`
- **THEN** capital remains `1000` even if the new symbol's default would be `1500`
- **AND** a higher viability floor is rejected on `capital_allocation`

#### Scenario: Re-derive an auto-derived amount when a default input changes

- **WHEN** an untouched policy-supplied amount is current and the user changes the preset, level count, order size, or center price
- **THEN** the amount is re-derived from the new inputs

#### Scenario: Reject a retained amount below a higher same-quote floor

- **WHEN** a user switches from `BTC/USDT` to `ETH/USDT` whose viability floor is above an untouched `1000`
- **THEN** capital remains `1000` and preview and save are rejected on `capital_allocation` with the required minimum

#### Scenario: Do not carry USDT capital into a BTC-quoted pair

- **WHEN** a user switches from `BTC/USDT` to `BNB/BTC` with untouched capital of `1000`
- **THEN** capital is not retained as `1000`, the field is re-derived in `BTC`, and the label identifies `BTC`

#### Scenario: Clear typed capital on a quote change

- **WHEN** a user typed capital `1000` and then changes the quote asset from `USDT` to `BTC`
- **THEN** the typed amount is cleared, the required `BTC` minimum is shown, and preview and save are blocked until a valid amount is entered

### Requirement: Symbol-aware capital default

For a configured stablecoin quote, the default SHALL be the configured amount, raised to the viability floor when higher; the buffer does not apply because the configured amount is the economic default. For any other quote, the default SHALL be the viability floor multiplied by the configured buffer. When no default can be derived, the field SHALL stay empty and preview and save SHALL remain blocked until the user supplies a value. Source-backed creation SHALL keep its snapshot capital.

#### Scenario: Stablecoin default is raised by the viability floor

- **WHEN** a stablecoin-quoted symbol has a market-viability floor above the configured stablecoin default
- **THEN** the untouched capital default uses the higher viability-derived amount

#### Scenario: Derive a non-stable quote default from the floor

- **WHEN** the quote asset has no configured default and market data is available
- **THEN** the untouched capital default is the viability floor multiplied by the configured buffer

#### Scenario: Use the configured default when venue minimums are zero

- **WHEN** a stablecoin-quoted symbol reports zero minimum amount and zero minimum notional
- **THEN** the untouched capital default is the configured stablecoin amount, not `0`

#### Scenario: Derive no non-stable default from a zero minimum

- **WHEN** a quote without a configured default reports zero minimum amount and zero minimum notional
- **THEN** capital stays empty and preview and save remain blocked until the user enters a value

#### Scenario: Source-backed capital is not auto-selected

- **WHEN** a bot is created from a completed backtest run
- **THEN** capital comes from the run snapshot and the symbol-aware default selection does not replace it

#### Scenario: No default without market data

- **WHEN** the quote asset changes to one with no configured default and market data is unavailable
- **THEN** capital is empty and preview and save stay blocked until the user enters a value

### Requirement: Minimum viable capital

The system SHALL calculate a minimum viable capital. It SHALL fund every buy level at the derived (quick) or submitted (advanced) order size and satisfy the exchange minimum notional. An order size below the exchange minimum amount remains an `order_quantity` rejection and does not raise the minimum. A capital below the minimum SHALL be rejected on `capital_allocation` before saving. The check SHALL NOT run when market data is unavailable or the minimum is not positive.

#### Scenario: Return a BTC minimum for a BTC-quoted pair

- **WHEN** the selected symbol is `BNB/BTC` and market data is available
- **THEN** the minimum viable capital is expressed in `BTC` and reflects the exchange minimums at the selected center price

#### Scenario: Derive an advanced-setup minimum from the submitted order size

- **WHEN** an advanced setup submits levels, an order quantity, and a center price with market data available
- **THEN** the minimum capital is the level count times the larger of the minimum notional and the order notional

#### Scenario: Reject capital below the minimum

- **WHEN** a user submits capital below the minimum viable capital for the selected symbol
- **THEN** creation fails on `capital_allocation`, the error states the required minimum, and no bot is saved

#### Scenario: Accept capital at the minimum

- **WHEN** capital equals the minimum viable capital and the rest of the setup is valid
- **THEN** the setup is accepted

#### Scenario: Missing market data skips the minimum

- **WHEN** market data cannot be fetched
- **THEN** the minimum-capital check does not run and creation can proceed with the user's value

#### Scenario: Edit previews keep stored capital

- **WHEN** an edit preview submits capital below the create-time viability floor
- **THEN** the create-only floor check does not run and the preview matches the update save path

### Requirement: Quote and base units in setup labels

Every setup field that uses a symbol asset SHALL display the asset derived from the selected symbol. Quote-denominated fields SHALL show the quote asset, base-denominated fields SHALL show the base asset, and rate or percentage fields SHALL show no asset. Labels SHALL update when the symbol changes.

#### Scenario: Label a BTC-quoted setup

- **WHEN** the selected symbol is `BNB/BTC`
- **THEN** capital allocation, center price, arithmetic spacing, trailing distance, and dynamic spacing fields are labeled in `BTC`, and order quantity fields are labeled in `BNB`

#### Scenario: Label a USDT-quoted setup

- **WHEN** the selected symbol is `BTC/USDT`
- **THEN** capital allocation and quote-denominated distances are labeled in `USDT`, and order quantity fields are labeled in `BTC`

#### Scenario: Leave rates and percentages unitless

- **WHEN** any symbol is selected
- **THEN** fee rate, stop loss, take profit, size multiplier, volatility multiplier, and hysteresis remain labeled as rates or percentages without an asset suffix

### Requirement: Exchange change re-anchors price-dependent setup

When the exchange changes, the setup flow SHALL re-fetch market data for the current symbol on the new exchange and SHALL clear or re-derive every price-dependent value before preview or save. If market data is unavailable on the new exchange, price-dependent values SHALL be cleared and preview and save SHALL remain blocked until the user enters a center price manually. Quote-scoped capital SHALL remain valid when the quote asset does not change.

#### Scenario: Re-anchor the same pair on another exchange

- **WHEN** a user changes the exchange while the symbol stays `BTC/USDT`
- **THEN** the center price, arithmetic spacing, distances, and order quantity are re-derived from the new exchange's market data

#### Scenario: Clear stale geometry when the pair is unavailable

- **WHEN** the selected symbol has no market data on the new exchange
- **THEN** the center price and price-dependent values are cleared, market data is reported unavailable, and preview and save are blocked until a center price is entered manually

#### Scenario: Stale exchange geometry cannot be submitted

- **WHEN** the exchange has changed but the form still holds price-dependent values from the previous exchange
- **THEN** preview and save use only the new exchange's re-anchored values

### Requirement: Re-anchored distances use symbol price precision

Re-anchored arithmetic spacing, trailing distance, and dynamic minimum, maximum, and initial spacing SHALL be rounded down to the selected symbol's price precision. A distance that rounds to zero SHALL be rejected on its field. Geometric spacing SHALL remain a fraction.

#### Scenario: Round a re-anchored distance to the symbol precision

- **WHEN** a distance is re-anchored for a symbol whose price precision is six decimal places
- **THEN** the stored distance is rounded down to six decimal places

#### Scenario: Reject a distance below one precision unit

- **WHEN** a re-anchored distance is smaller than one unit at the symbol's price precision
- **THEN** the setup is rejected on that distance field and preview is blocked

#### Scenario: Keep a geometric spacing fraction

- **WHEN** the symbol changes while the form uses geometric spacing with a `0.4` percent fraction
- **THEN** the fraction remains `0.4` percent and is not rounded to a price distance

#### Scenario: Precision changes with the symbol

- **WHEN** the user switches from a two-decimal symbol to a six-decimal symbol
- **THEN** subsequent distance rounding uses the new symbol's precision

### Requirement: Submitted distances must fit symbol price precision

A submitted arithmetic spacing or absolute distance that price precision cannot represent SHALL be rejected on its field, not silently reinterpreted. The rejection SHALL NOT run when market data or precision is unavailable, for edit previews, or for source-backed snapshots; those distances are read-only or stored. Quick-preset values are server-derived and exempt; a positive derived trailing distance that would truncate to zero SHALL keep its unrounded value.

#### Scenario: Reject an over-precision submitted distance

- **WHEN** a user submits an arithmetic spacing with more decimal places than the symbol's price precision
- **THEN** the setup is rejected on `spacing_value` and no bot is saved

#### Scenario: Quick preset derived distance skips the rejection

- **WHEN** a quick preset derives a trailing distance with more decimal places than the symbol's price precision
- **THEN** the submitted-distance rejection does not run, and a value that would truncate to zero keeps its unrounded form

#### Scenario: Missing precision skips the distance check

- **WHEN** a submitted distance cannot be checked because market data or price precision is unavailable
- **THEN** the precision rejection does not run and validation continues with the other rules

#### Scenario: Edit previews skip the create-only distance check

- **WHEN** an edit preview submits a stored distance with more decimal places than the current market precision
- **THEN** the precision rejection does not run and the preview matches the update save path

### Requirement: Plan levels stay distinct after precision rounding

After rounding generated level prices to the symbol's price precision, the plan evaluator SHALL reject a setup whose level prices are no longer positive and distinct.

#### Scenario: Reject duplicate levels after rounding

- **WHEN** two generated level prices become equal after rounding to the symbol's price precision
- **THEN** the plan evaluator rejects the setup with a spacing error and no bot is saved
