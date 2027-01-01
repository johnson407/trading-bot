# execution-parity Specification

## Purpose

Defines the agreement between paper, replay, and live execution so that identical inputs produce identical trading decisions wherever the modes share a decision, and so that live and replay account for fills the same way. Paper and replay simulate fills; live consumes venue-reported fills.

## Requirements

### Requirement: Order admission agreement

Given the same bot state, risk limits, and candidate order, paper and replay SHALL reach the same accept-or-reject decision for the same reason, and live SHALL apply the same capital, position-notional, and open-order policy before placing. Daily-loss and protective-exit conditions are risk actions, not order admission decisions.

#### Scenario: Order inside every limit is accepted

- **WHEN** a candidate order would leave free quote non-negative and stay within the position-notional and open-order limits
- **THEN** live, paper, and replay all accept the order

#### Scenario: Buy exceeds available capital

- **WHEN** a buy's notional plus its fee would exceed free quote inventory after reserving open buys and their fees
- **THEN** live, paper, and replay all reject it with the same capital rejection reason

#### Scenario: Resting buy fees are reserved

- **WHEN** a new buy would fit free quote but the fees on open buys make the reservation exceed it
- **THEN** live, paper, and replay all reject it with the same capital rejection reason

#### Scenario: Order exceeds position notional

- **WHEN** a candidate order would take open position notional above the configured maximum
- **THEN** live, paper, and replay all reject it with the same exposure rejection reason

#### Scenario: Open-order cap reached

- **WHEN** the bot already holds the maximum number of open orders and a new order is proposed
- **THEN** live, paper, and replay all reject it with the same open-order rejection reason

### Requirement: Risk pause agreement

When the current day's loss reaches the applicable per-bot or account limit, or a protective exit triggers, live and paper SHALL pause the affected bot, cancel its open orders, and record a risk event. Replay SHALL end with its existing `risk_pause` outcome for a daily-loss breach, or its existing terminal protective-exit outcome, and SHALL cancel its simulated orders without writing bot, risk, or activity records. A risk breach SHALL NOT be reported as an order rejection.

#### Scenario: Daily loss pauses rather than rejects

- **WHEN** a bot's current-day loss reaches its applicable daily-loss limit
- **THEN** live and paper pause the bot, cancel open orders, and record a risk event; replay ends in `risk_pause` with simulated orders canceled and no persisted risk record

#### Scenario: Replay keeps its risk pause

- **WHEN** a replay reaches the daily-loss limit
- **THEN** the replay ends in `risk_pause` with its simulated orders canceled, without writing a bot, risk, or activity record

#### Scenario: Account limit pauses every affected bot

- **WHEN** the account daily-loss limit is reached
- **THEN** every running live or paper bot pauses and its open orders are canceled; replay, which has no account, applies only its per-run limit

### Requirement: Fill matching agreement

Given the same resting orders and the same observed price path, paper and replay SHALL fill the same orders at the same prices and quantities and apply the same fee rule. A crossed order SHALL fill at the better of its limit price and the observed price for the full remaining quantity, so a gap does not fill at a stale limit. Live SHALL consume venue-reported fills and SHALL NOT simulate matching.

#### Scenario: Buy limit is crossed

- **WHEN** the observed price is at or below an open buy limit
- **THEN** paper and replay both fill that buy at the lower of its limit price and the observed price, for the full remaining quantity

#### Scenario: Sell limit is crossed

- **WHEN** the observed price is at or above an open sell limit
- **THEN** paper and replay both fill that sell at the higher of its limit price and the observed price, for the full remaining quantity

#### Scenario: Price gaps through a buy limit

- **WHEN** the observed price trades below an open buy limit
- **THEN** paper and replay fill at the lower observed price, not the stale limit

#### Scenario: Price stays inside the grid

- **WHEN** no open order's limit price is reached by the observed price
- **THEN** neither paper nor replay fills an order

#### Scenario: Fee is applied identically

- **WHEN** a paper or replay fill occurs
- **THEN** the fee equals fill price times filled quantity times the bot's fee rate, and both modes report the same quote-equivalent fee and accounting result

### Requirement: Grid synchronization agreement

Given the same current grid state, open orders, and desired ladder, live, paper, and replay SHALL produce the same order placements and cancellations. A desired ladder that already matches the current one SHALL produce no order changes. A changed ladder SHALL cancel every open order from the replaced grid and place the new armed levels, including levels whose price is unchanged. All modes SHALL apply the same rule for an intent that is already crossed by the market at placement time.

#### Scenario: Matching ladder produces no changes

- **WHEN** the desired ladder equals the current grid and levels
- **THEN** all modes place and cancel nothing

#### Scenario: Changed ladder is reconciled

- **WHEN** the desired ladder differs from the current grid
- **THEN** all modes cancel every open order that belonged to the replaced grid and place the missing armed levels

#### Scenario: Shared levels are re-placed after replacement

- **WHEN** an order belonged to the replaced grid at a price that remains in the desired ladder
- **THEN** all modes cancel it with the replaced grid and place the new armed order for that level

#### Scenario: Crossed intents are skipped identically

- **WHEN** a desired level is already crossed by the market at placement time
- **THEN** live, paper, and replay all skip that intent, none of them places it as a marketable order, and paper and replay record no simulated fill for the skipped intent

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

### Requirement: Strategy resolution agreement

Every strategy key accepted for a running bot SHALL be replayable, and an unknown key SHALL be rejected in both runtime execution and replay with the same failure.

#### Scenario: Known strategy resolves in both modes

- **WHEN** a bot stores a strategy key that is registered for execution
- **THEN** both runtime execution and replay initialize that strategy

#### Scenario: Unknown strategy is rejected in both modes

- **WHEN** a bot stores an unregistered strategy key
- **THEN** both runtime execution and replay refuse to initialize it and report the same unknown-strategy failure

### Requirement: Parity is continuously verified

The engine test suite SHALL contain executable fixtures that evaluate the same scenario through the paths that share a decision and fail when their decisions differ. Fixtures SHALL cover order admission, risk pause, fill matching, grid synchronization, portfolio accounting, and strategy resolution. At least one fixture SHALL drive the paper tick and a fake live venue, so kernel-only tests cannot satisfy this requirement.

#### Scenario: Divergent decisions fail verification

- **WHEN** a parity fixture produces different admissions, risk actions, fills, grid changes, or accounting between paths
- **THEN** the engine test suite fails and identifies the diverging behavior

#### Scenario: All parity areas are covered

- **WHEN** the parity suite runs
- **THEN** it exercises at least one order-admission, risk-pause, fill-matching, grid-synchronization, portfolio-accounting, and strategy-resolution scenario

#### Scenario: A pass-through bug is visible

- **WHEN** the paper tick or live path stops calling the shared decision function
- **THEN** the paper-tick or fake-venue parity fixture fails

### Requirement: Parity does not weaken live-only safeguards

Live-only safeguards — credentials, the live-enabled gate, venue confirmations, and exchange I/O — SHALL remain outside the shared execution policy. Replay and paper SHALL run without live credentials and with live trading disabled.

#### Scenario: Replay runs with live trading disabled

- **WHEN** a backtest runs with no exchange credentials and `TRADING_LIVE_ENABLED` false
- **THEN** it completes without attempting venue access

#### Scenario: Live gate still blocks an unconfirmed place

- **WHEN** live execution is disabled or the bot confirmation does not match
- **THEN** no order is sent to the exchange, regardless of the shared admission policy
