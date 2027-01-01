# Spec Delta

## MODIFIED Requirements

### Requirement: Fill fee currency follows the traded pair

The fee currency of a fill SHALL default to the bot's quote asset, never `USDT`. Paper fills use the quote asset. Live fills SHALL preserve the venue trade fee asset; a fee amount without an asset SHALL record an empty fee currency and change no inventory, realized P&L, or fees paid. Configured-rate fallback uses the quote asset only when no fee is reported. Failed retrieval SHALL fabricate no fee or currency; missing asset and symbol SHALL fail closed.

#### Scenario: Paper BNB/BTC fill fee

- **WHEN** a paper `BNB/BTC` fill is recorded
- **THEN** the fill's fee currency is `BTC`

#### Scenario: Live response omits fee detail

- **WHEN** a Binance order snapshot for `BNB/BTC` omits fill commission detail and no venue trade record supplies a fee asset
- **THEN** the fee currency is `BTC`, not `USDT`

#### Scenario: Venue trade reports fee without an asset

- **WHEN** a retrieved live trade reports a fee amount without a fee asset
- **THEN** the fill records the fee with an empty fee currency and does not change inventory, realized P&L, or fees paid

#### Scenario: Exchange reports a third-asset fee

- **WHEN** a live `BNB/BTC` fill reports its fee in `BNB`
- **THEN** the fill preserves `BNB` as the fee currency and does not relabel it as the quote asset

#### Scenario: Missing symbol and fee asset fails closed

- **WHEN** an order payload has no reported fee asset and the caller does not supply the canonical bot symbol
- **THEN** fee mapping records an explicit error and does not assume `USDT`

#### Scenario: Malformed symbol fails closed

- **WHEN** a fill cannot derive the pair's quote asset
- **THEN** the engine records an explicit error and does not record the fee under `USDT`

## ADDED Requirements

### Requirement: Live fill venue trade retrieval

The engine SHALL obtain live fill quantity, price, fee, fee asset, and venue trade ID from venue trade records. Each trade SHALL persist once under an order-scoped fill identifier. Configured-rate fallback SHALL apply only when a retrieved trade or order reports no fee. If trade retrieval fails or returns no trade for a positive newly filled quantity, local filled quantity and inventory SHALL remain unchanged, no fee SHALL be fabricated, and synchronization SHALL retry with backoff.

#### Scenario: Filled order discovered during synchronization

- **WHEN** live order synchronization sees an order whose executed quantity advanced and the exchange trade record reports commission in the base asset
- **THEN** the engine records the trade with its venue trade identifier, quantity, price, fee amount, and base-asset fee currency

#### Scenario: Multiple partial fills across synchronizations

- **WHEN** two venue trades for the same order are observed on consecutive synchronizations
- **THEN** each trade is applied once with its own fee, no cumulative fee is double-counted, and the order's total filled quantity still matches the venue

#### Scenario: Venue reports no fee

- **WHEN** neither the venue trade record nor the order reports a fee and the bot has a configured fee rate
- **THEN** the engine falls back to the configured rate in the quote asset

#### Scenario: Venue trade lookup fails or lags

- **WHEN** an order snapshot advances its executed quantity but venue trade retrieval fails or returns no trades for the new quantity
- **THEN** local filled quantity and inventory remain unchanged, no fallback fee is fabricated, and a later synchronization retries
