# bot-provisioning Specification

## Purpose

Lets a user configure a runnable trading bot from a small set of understandable choices by deriving grid mechanics from safe presets, previewing the resulting ladder before saving, and separating configurations that can never work from configurations that merely exceed a soft limit.

## Requirements

### Requirement: Preset catalog

The system SHALL expose a backend-owned catalog of named setup presets. Each preset SHALL define a strategy, a level count, a percentage spacing, a capital utilization factor, and any strategy-specific defaults, and SHALL NOT depend on the traded symbol or a hardcoded absolute price. Every preset SHALL produce a buy-side notional and an open-order count within the default risk limits.

#### Scenario: Preset is symbol-agnostic

- **WHEN** a user applies the same preset to `BTC/USDT` and to `ETH/USDT` with the same capital allocation
- **THEN** the preset derives spacing and order quantity from the submitted symbol and center price rather than from fixed absolute amounts

#### Scenario: Preset fits default limits

- **WHEN** a preset is applied with the default risk limits and a capital allocation of `1000`
- **THEN** the resulting configuration has a buy-side notional and an open-order count within those defaults

### Requirement: Quick-setup derivation

Given a preset, a capital allocation, a center price, a level count, and a percentage spacing, the system SHALL derive the order quantity and the strategy configuration using decimal arithmetic only. The derived quantity SHALL be the allocated capital multiplied by the preset utilization factor, divided by the level count and the center price.

#### Scenario: Derive quantity from capital

- **WHEN** a user supplies capital `1000`, `6` levels per side, and a center price of `50000` with a utilization factor of `0.8`
- **THEN** the derived order quantity is that of `800 / (6 x 50000)` and no floating-point value is used

#### Scenario: Percentage spacing maps to geometric spacing

- **WHEN** a user selects a preset with percentage spacing and turns on advanced fields
- **THEN** the advanced fields show geometric spacing with that percentage as a fraction, and the same values are submitted

### Requirement: Setup plan evaluation

The system SHALL evaluate a bot setup without persisting it and SHALL return the generated grid levels, each level's side, price, quantity, and notional, plus order count, buy notional, and sell notional. The same Go-engine evaluation SHALL serve preview, creation, and update. Before reporting a setup as valid, evaluation SHALL truncate prices and quantities to the market's precision and reject values that round to zero or fall below a minimum.

#### Scenario: Evaluate a valid setup

- **WHEN** a valid setup is evaluated
- **THEN** the response lists one buy level per step below the center and one sell level per step above it, with totals that match the level list

#### Scenario: Preview and save agree

- **WHEN** a setup is previewed and then submitted unchanged
- **THEN** the saved bot's grid matches the previewed levels and totals

#### Scenario: Engine performs the evaluation

- **WHEN** a user previews or saves a setup
- **THEN** the Go engine evaluates the plan and Laravel does not invoke a PHP strategy class

#### Scenario: Engine unavailable fails closed

- **WHEN** the engine evaluate interface is unreachable
- **THEN** preview and save both fail with a clear error and no bot is persisted

#### Scenario: Rounded order is too small

- **WHEN** a level price or order quantity truncates to zero at the market's precision
- **THEN** evaluation rejects the setup and identifies the affected field

#### Scenario: Rounded order misses a minimum

- **WHEN** a level price or order quantity after truncation falls below the minimum amount or minimum notional
- **THEN** evaluation rejects the setup and identifies the affected field

### Requirement: Dynamic initial spacing field

The dynamic-grid setup form SHALL expose an optional positive `initial_spacing`. Preview, create, update, and backtest setup SHALL carry the value to the strategy, and the engine SHALL clamp it to the configured minimum and maximum spacing. When omitted, the strategy SHALL use `min_spacing`.

#### Scenario: Initial spacing is submitted

- **WHEN** a dynamic-grid setup supplies `initial_spacing`
- **THEN** preview, create, update, and backtest pass it through and the first ladder uses the clamped value

#### Scenario: Initial spacing is omitted

- **WHEN** a dynamic-grid setup omits `initial_spacing`
- **THEN** the first ladder uses `min_spacing`

#### Scenario: Invalid initial spacing is rejected

- **WHEN** `initial_spacing` is zero, negative, or non-numeric
- **THEN** validation fails on the `initial_spacing` field and no bot is saved

### Requirement: Preflight rejections

The system SHALL reject, before a bot is saved, a setup that can never place a valid order: geometric spacing greater than or equal to `1`, a generated level price that is zero or negative, duplicate level prices, or, when market data is available, an order quantity below the exchange minimum amount or an order notional below the exchange minimum notional. Rejections SHALL identify the offending field, and no bot SHALL be created.

#### Scenario: Reject geometric spacing of one or more

- **WHEN** a user submits geometric spacing of `1` or greater
- **THEN** creation fails with a spacing error and no bot is created

#### Scenario: Reject a level below the exchange minimum

- **WHEN** market data is available and the configured order quantity is below the exchange minimum amount
- **THEN** creation fails with a quantity error and no bot is created

#### Scenario: Missing market data is not a rejection

- **WHEN** market data cannot be fetched and the configuration is otherwise valid
- **THEN** creation proceeds without the exchange-minimum check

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

### Requirement: Effective limits for preflight

Preflight evaluation SHALL use the same effective risk limits as execution, resolving bot scope, then user scope, then configuration defaults, and SHALL read them without creating or modifying any risk-limit record.

#### Scenario: Read limits without mutation

- **WHEN** a user previews a setup before ever creating a bot
- **THEN** the effective limits are resolved from defaults and user scope and no risk-limit row is written

#### Scenario: User limits are reflected

- **WHEN** a user has raised `max_position_notional` on the Risk Limits page
- **THEN** preflight warnings use the raised value rather than the default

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

### Requirement: Preview without persistence

The system SHALL provide an authenticated preview that persists no bot, no grid, no order, and no risk-limit change, and that returns the evaluated plan, effective limits, warnings, and any market data used. Preview requests SHALL be rate limited together with other bot-control actions. Preview evaluation SHALL NOT make private exchange calls.

#### Scenario: Preview leaves no records

- **WHEN** a user previews a valid setup repeatedly
- **THEN** the bot, grid, order, and risk-limit tables are unchanged

#### Scenario: Preview requires authentication

- **WHEN** an unauthenticated request reaches the preview endpoint
- **THEN** the request is redirected to sign in and no evaluation result is returned

### Requirement: Source-backed settings are derived server-side

When a bot is created from a completed backtest run, the server SHALL derive its exchange, symbol, strategy, capital allocation, fee rate, strategy configuration, and protective exits from the run's immutable snapshot before request validation and engine plan evaluation. Browser-submitted source-derived values SHALL NOT be trusted.

#### Scenario: Snapshot settings are mapped for every grid strategy
- **WHEN** a source-backed bot is created from a simple, trailing, martingale, or dynamic grid run
- **THEN** the bot receives that strategy's center price, level count, spacing, order quantity, and strategy-specific parameters from the snapshot

#### Scenario: Level count falls back to the snapshot key
- **WHEN** the snapshot contains `levels_per_side` but not `level_count`
- **THEN** the mapper uses `levels_per_side` as the level count

#### Scenario: Sweep overrides are preserved
- **WHEN** the source run is a sweep run
- **THEN** the bot receives the run's swept center price, spacing, and level values rather than the original bot values

#### Scenario: Protective exits are copied
- **WHEN** the snapshot contains protective exits
- **THEN** the created bot receives those stop-loss, take-profit, and range settings

#### Scenario: Absent protective exits use defaults
- **WHEN** the snapshot has no protective exit section
- **THEN** the bot uses the normal creation defaults and creation still succeeds

#### Scenario: Dynamic grid zero spacing is handled
- **WHEN** a dynamic-grid snapshot carries a zero or absent spacing value
- **THEN** the mapper does not submit a zero value that fails validation and instead uses a valid omission or positive value

#### Scenario: Tampered source settings are rejected
- **WHEN** a client submits source-derived settings that differ from the run snapshot
- **THEN** validation and creation use the snapshot values and the created bot matches the source

#### Scenario: Preview and store agree
- **WHEN** the source-backed form requests a preview and then submits the same plan
- **THEN** preview and store derive the same settings from the source snapshot

#### Scenario: Source run deleted while the form is open
- **WHEN** the source run is deleted after the form opens but before submission
- **THEN** the request is rejected and no bot is created

### Requirement: Source-backed creation is paper and idle

Source-backed creation SHALL force paper mode, create the bot idle, persist the source link atomically, use the user's current risk limits, and SHALL NOT publish a start command.

#### Scenario: Paper mode is enforced
- **WHEN** a user attempts to create a source-backed bot with live mode
- **THEN** the request is rejected and no bot is created

#### Scenario: Bot is created idle
- **WHEN** a source-backed bot is created successfully
- **THEN** it is in paper mode with idle status and no start command is published

#### Scenario: Risk limits are current
- **WHEN** a source-backed bot is created
- **THEN** its risk limits come from the user's current limits, not from the historical backtest snapshot

#### Scenario: Engine preview unavailable fails closed
- **WHEN** the engine cannot evaluate the source-backed plan
- **THEN** validation fails and no bot is created

#### Scenario: Missing strategy configuration blocks creation
- **WHEN** the source run snapshot has no usable strategy configuration
- **THEN** the request is rejected and no bot is created

#### Scenario: Source link is persisted atomically
- **WHEN** source-backed creation succeeds
- **THEN** the bot, inventory, strategy configuration, protective exits, source link, and `bot.created` activity are committed together

### Requirement: Engine evaluate interface is internal

The engine evaluate interface used for preview and save validation SHALL be reachable only on the internal application network and SHALL NOT be published on the public HTTP surface or published to the host. If the engine HTTP port is published to the host, the evaluate interface SHALL require a shared internal token.

#### Scenario: Preview endpoint is internal

- **WHEN** an unauthenticated client on the public HTTP surface requests the engine evaluate path directly
- **THEN** the path is not served by the public reverse proxy

#### Scenario: Host-published port requires a token

- **WHEN** the engine HTTP port is published to the host and a client calls the evaluate interface without the internal token
- **THEN** the request is rejected and no plan is evaluated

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
