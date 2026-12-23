# Proposal

## Why

The first live production canary aborted after a buy fill because the engine ignored a base-asset commission: local base inventory stayed at the gross bought quantity while the venue charged the fee in BTC, so the adjacent sell was rejected for insufficient balance and the bot paused. The engine also never receives real commission detail for fills discovered during order synchronization, so the fill was recorded with `fee=0` in the quote asset instead of the venue's BTC fee.

## What Changes

- Retrieve and persist actual venue trade fills for live orders, including venue trade ID, fee amount, and fee asset, instead of relying only on order snapshots that omit commission detail. Keep the configured fee-rate fallback only when the venue genuinely reports no fee.
- Account for base-asset fees in inventory: a base-denominated fee reduces base inventory on buys and sells (buys receive `quantity - fee`; sells dispose `quantity + fee`), decreases realized P&L at fill-price value on buys and average-entry cost on sells, and increases `fees_paid` at fill-price value. Quote-asset fees keep their current behavior; third-asset fees remain recorded only without changing base/quote inventory, realized P&L, or `fees_paid`.
- Bound live sell placement to available base after fees and reserved sells, capped by exchange free base, floored to the venue amount step, and checked against minimum amount and notional. Cap a sell down to the available quantity rather than submitting more base than is free, skipping only when the floored quantity is below venue minimums.
- Preserve the existing live rejection safety path: an insufficient-balance rejection still records the rejected order, risk events, and a safe pause/cancel with no phantom open order.
- Update the specs and docs that currently state base-asset fees leave base inventory unchanged, and add regression coverage for base, quote, and third-asset fees plus sell sizing and rejection safety.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `grid-trading`: Inventory accounting changes so a base-asset fee reduces base inventory rather than leaving base quantity unchanged; sell placement bounds also enforce live free base.
- `risk-controls`: Live fill fee handling changes so base-asset fees affect base inventory and quote-equivalent realized P&L and fees paid; third-asset fees remain record-only.
- `exchange-connectivity`: Live fill discovery retrieves venue trade-level fee detail and preserves the reported fee asset instead of defaulting synced fills to quote-only fallback.
- `execution-parity`: Portfolio accounting in the shared kernel supports base-asset fees while preserving parity for quote-fee paper and replay fills.
- `bot-runtime`: Live order synchronization and placement reconcile venue trade fills idempotently and cap sell quantities to available base.

## Impact

- Go engine: `engine/internal/exchange` (Binance/MAX adapters and client contract), `engine/internal/execution` (fill and portfolio accounting), `engine/internal/runtime` (live fill sync, sell placement sizing, order changes), and `engine/internal/store/postgres/live.go` (idempotent trade-fill persistence).
- Tests: exchange parser/adapter tests, execution portfolio tests, runtime live fee/placement/integration tests, and parity fixtures.
- Specs and docs: `openspec/specs/grid-trading`, `risk-controls`, `exchange-connectivity`, `execution-parity`, `bot-runtime`, plus `docs/risk.md`, `docs/engine.md`, and `docs/exchanges.md`.
- No database migration is expected: fills already persist fee, fee currency, and exchange fill ID; live placement may add a private balance lookup.
- Safety posture is unchanged: no live-gate bypass, no automatic resume of safety pauses, and no change to the production kill-switch/rollback path.
