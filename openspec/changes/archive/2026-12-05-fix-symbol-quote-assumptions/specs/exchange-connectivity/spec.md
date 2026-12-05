# Spec Delta

## ADDED Requirements

### Requirement: Fill fee currency follows the traded pair

The fee currency of a fill SHALL default to the bot's quote asset, never to `USDT` or another fixed asset. A paper fill SHALL record its fee in the quote asset. A live fill SHALL preserve a fee asset reported by the exchange, and SHALL use the quote asset when the exchange reports a fee amount without an asset or omits the fill-level fee detail. When neither a reported fee asset nor a canonical bot symbol is available, the adapter SHALL fail closed rather than assuming `USDT`.

#### Scenario: Paper BNB/BTC fill fee

- **WHEN** a paper `BNB/BTC` fill is recorded
- **THEN** the fill's fee currency is `BTC`

#### Scenario: Live response omits fee detail

- **WHEN** a Binance order response for `BNB/BTC` reports a commission amount but no `fills` array with a commission asset
- **THEN** the fee currency is `BTC`, not `USDT`

#### Scenario: Exchange reports a third-asset fee

- **WHEN** a live `BNB/BTC` fill reports its fee in `BNB`
- **THEN** the fill preserves `BNB` as the fee currency and does not relabel it as the quote asset

#### Scenario: Missing symbol and fee asset fails closed

- **WHEN** an order payload has no reported fee asset and the caller does not supply the canonical bot symbol
- **THEN** fee mapping records an explicit error and does not assume `USDT`

#### Scenario: Malformed symbol fails closed

- **WHEN** a fill cannot derive the pair's quote asset
- **THEN** the engine records an explicit error and does not record the fee under `USDT`
