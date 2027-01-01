# Spec Delta

## MODIFIED Requirements

### Requirement: Portfolio accounting agreement

Live, paper, and replay SHALL report the same base and quote inventory, average entry price, realized P&L, and fees paid for the same fills and inventory. Paper and replay start flat with allocated quote capital; live starts from loaded inventory seeded from allocated capital and reconciled fills. Fees SHALL apply identically in every mode according to their reported asset; third-asset fees are record-only.

#### Scenario: Buy then sell

- **WHEN** the same buy fill is followed by the same sell fill in every mode
- **THEN** all modes report identical base inventory, quote inventory, average entry price, and realized profit and loss

#### Scenario: Paper and replay start flat

- **WHEN** a paper bot or a replay begins with no inventory
- **THEN** it starts with quote inventory equal to allocated capital, zero base inventory, and zero average entry price

#### Scenario: Live starts from its loaded inventory

- **WHEN** a live bot starts
- **THEN** its accounting begins from the inventory loaded for the bot, seeded from allocated capital and updated by reconciled fills, rather than initializing inventory from a separate venue-balance snapshot; the live-start free-quote balance check still runs

#### Scenario: Fees reduce realized profit

- **WHEN** a completed round trip is charged fees in every mode
- **THEN** all modes report the same net realized profit after the quote-equivalent fees

#### Scenario: Base-asset fee agreement

- **WHEN** the same fill carrying a base-asset fee is applied in every mode
- **THEN** all modes report the same base inventory after the fee (net base on buys; quantity plus fee on sells), the same quote inventory, the same realized profit and loss (fill-price value on buys, average-entry cost on sells), and the same fees paid at fill-price value

#### Scenario: Third-asset fee agreement

- **WHEN** the same fill carrying a third-asset fee is applied in every mode
- **THEN** all modes record the fee without changing base inventory, quote inventory, realized profit and loss, or fees paid
