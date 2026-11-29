# Spec Delta

## MODIFIED Requirements

### Requirement: Live fill fees

Live fills SHALL record the fee reported by the exchange, prorated across partial fills without double-counting a cumulative fee. An unreported fee SHALL fall back to the bot's configured fee rate; an explicit zero SHALL remain zero; a negative fee SHALL be credited as a rebate. Only a fee denominated in the quote asset SHALL reduce realized profit and loss or increase fees paid.

#### Scenario: Record an exchange fee

- **WHEN** a live fill is synchronized and the exchange reports a fee in the quote asset
- **THEN** the fill stores that fee and realized profit and loss reflects it

#### Scenario: Fall back to the configured rate

- **WHEN** a live fill is synchronized and the exchange reports no fee while the bot has a fee rate
- **THEN** the fee is computed from the filled notional and the bot fee rate

#### Scenario: Keep an explicit zero fee

- **WHEN** the exchange reports a fee of zero while the bot has a configured fee rate
- **THEN** the recorded fee is zero and no fallback is applied

#### Scenario: Credit a rebate

- **WHEN** the exchange reports a negative fee
- **THEN** realized profit and loss is increased by the rebate and fees paid is reduced

#### Scenario: Fee denominated in the base asset

- **WHEN** the exchange reports a fee in the base asset
- **THEN** the fill records the fee and its currency, and base quantity, quote inventory, realized profit and loss, and fees paid are unchanged

#### Scenario: Fee denominated in a third asset

- **WHEN** the exchange reports a fee in an asset other than the base or quote asset
- **THEN** the fill records the fee and its currency, and quote inventory, realized profit and loss, and fees paid are unchanged
