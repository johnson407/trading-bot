# market-symbols Specification

## Purpose

Defines one canonical way to parse, normalize, validate, and render trading-pair symbols so every component agrees on the base asset, the quote asset, and the exchange-specific symbol, without inventing a default quote asset.

## Requirements

### Requirement: Canonical symbol parsing and normalization

The system SHALL represent a trading pair as exactly two non-empty asset segments separated by one `/`, in `BASE/QUOTE` order, using uppercase letters and digits. Every request and form boundary SHALL trim surrounding whitespace and uppercase the input before validation. It SHALL reject a missing segment, an empty segment, more than one separator, a segment outside 2-12 characters, unsupported characters, or identical base and quote assets.

#### Scenario: Normalize a lowercase symbol

- **WHEN** a user enters ` bnb/btc `
- **THEN** the system accepts it as the canonical symbol `BNB/BTC`

#### Scenario: Reject a symbol without a quote asset

- **WHEN** a user enters `BNB`
- **THEN** validation reports a field-level symbol error and no bot, preview, or backtest is created

#### Scenario: Reject identical base and quote assets

- **WHEN** a user enters `BTC/BTC`
- **THEN** validation rejects the symbol because the base and quote assets are the same

#### Scenario: Reject an unsupported character

- **WHEN** a user enters `BNB-BTC` or `BNB/BTC/USDT`
- **THEN** validation rejects the symbol rather than guessing which segments are the pair

### Requirement: Quote asset derivation never invents an asset

Any component that needs a symbol's quote asset SHALL derive it from the canonical symbol. It SHALL NOT substitute `USDT`, a configured default, or any other asset when the quote segment is absent or unreadable. A component that cannot derive the quote asset SHALL fail closed with an explicit error instead of using a fallback.

#### Scenario: Derive a non-USDT quote asset

- **WHEN** the canonical symbol is `BNB/BTC`
- **THEN** every consumer derives `BTC` as the quote asset

#### Scenario: Malformed symbol has no fallback quote asset

- **WHEN** a symbol is malformed or has no quote segment
- **THEN** quote derivation returns no asset and reports an error, and no consumer treats the quote as `USDT`

#### Scenario: Engine refuses a missing quote asset

- **WHEN** the engine receives a bot or plan request with a malformed symbol
- **THEN** it rejects the request before placing an order or writing a fill

### Requirement: Venue symbol conversion is explicit

Exchange and market-data adapters SHALL convert the canonical symbol to the venue's required representation at the adapter boundary. Conversion SHALL preserve the canonical symbol for storage, display, plan evaluation, and accounting.

#### Scenario: Convert for Binance

- **WHEN** the canonical symbol is `BNB/BTC` and the venue is Binance
- **THEN** the adapter sends `BNBBTC` and the stored and displayed symbol remains `BNB/BTC`

#### Scenario: Convert for MAX

- **WHEN** the canonical symbol is `BNB/BTC` and the venue is MAX
- **THEN** the adapter sends `bnbbtc` and the stored and displayed symbol remains `BNB/BTC`

#### Scenario: Market data uses the venue representation

- **WHEN** the engine subscribes to market data for `BNB/BTC`
- **THEN** the subscription is keyed by the venue representation and the consumer resolves each event to the canonical symbol

### Requirement: Symbol identity survives persistence and evaluation

The symbol a user selects SHALL be the symbol persisted on the bot and its backtest run, included in the plan request, evaluated by the engine, used for market data, and attributed to every order and fill through that bot. Orders and fills resolve the symbol from their bot; no separate order or fill symbol column is required. No stage SHALL replace the selected symbol with a different pair or a hardcoded default.

#### Scenario: Create a BNB/BTC bot

- **WHEN** a user creates or previews a bot with `BNB/BTC`
- **THEN** the persisted bot, plan response, market-data request, and generated orders all refer to `BNB/BTC`

#### Scenario: Attribute an order to the bot symbol

- **WHEN** a `BNB/BTC` bot places an order or records a fill
- **THEN** the order and fill are attributed to `BNB/BTC` through the bot, and no order or fill is attributed to a different pair

#### Scenario: Empty symbol is rejected rather than defaulted

- **WHEN** a request omits the symbol
- **THEN** validation rejects the request instead of defaulting to `BTC/USDT` or `PREVIEW/USDT`

#### Scenario: Backtest keeps the source symbol

- **WHEN** a backtest is created from a `BNB/BTC` bot
- **THEN** the run snapshot and every candle request use `BNB/BTC`
