# Design

## Context

See `proposal.md` for the production canary failure. Two current-state facts shape this design:

1. Live synchronization discovers fills from order snapshots (`OrderByClientID`/`OpenOrders`/`Cancel`). Binance order snapshots carry `executedQty` but not per-trade commission detail, while the parser only inspects `fills[0]`. As a result, synced live fills fall back to the bot's configured `fee_rate` (zero in the canary) and default `FeeCurrency` to the quote asset.
2. `execution.Portfolio.Apply` uses only `QuoteFee`; `BuildLiveOrderChange` explicitly zeros `QuoteFee` for non-quote fees. The shared kernel has no way to reduce base inventory for a base-denominated commission. Existing specs/docs encoded that limitation as intended behavior.

The engine already has durable fill idempotency through `fills(exchange, exchange_fill_id)`, a strategy `OnFill` queue keyed by `fills.strategy_applied_at`, and a safe insufficient-balance rejection path. The fix should reuse those mechanisms rather than add a parallel accounting path.

## Goals / Non-Goals

**Goals:**

- Make live fill accounting agree with venue balances when the venue charges commission in the base or quote asset.
- Source real commission amounts and fee assets from venue trade records, preserving exact per-trade data across partial fills and restarts.
- Prevent live sell placement from submitting more base than is free after fees, while keeping the grid cycle closing by capping to the available quantity floored to venue step.
- Keep third-asset fees record-only without inventing a quote conversion.
- Keep paper/replay behavior and all live safety gates/pause semantics unchanged except for the corrected accounting rules.

**Non-Goals:**

- No change to live-mode confirmation, credential checks, live gate, kill switch, or auto-resume rules.
- No automatic conversion of third-asset fees (for example BNB) into quote or base inventory.
- No whole-wallet balance reconciliation into per-bot inventory, and no per-bot attribution on shared accounts.
- No change to strategy sizing rules beyond bounding the submitted live sell quantity; strategy `FillEvent.Quantity` remains the gross venue-filled quantity.
- No bot migration or automatic flatten of existing dust.

## Decisions

### 1. Venue trade records are the live fee source

Add a normalized live-trade lookup to the exchange client contract (for example `OrderTrades(ctx, symbol, exchangeOrderID)` returning trade ID, order ID, side, price, quantity, optional fee, fee asset, and timestamp).

- Binance maps `GET /api/v3/myTrades` filtered by order ID: `tradeId` is the venue trade ID, `price`/`qty` are trade price/quantity, and `commission`/`commissionAsset` are fee and asset. `commission` is parsed with an optional decimal so an explicit zero stays zero.
- MAX returns an explicit unsupported trade-lookup error in this change because MAX live remains blocked; no fee asset is guessed. Adapters that expose per-trade commission use their equivalent endpoint.
- The runtime fetches trades only when an order snapshot shows filled quantity advancement or has unapplied venue trades. A trade lookup failure or an empty trade result for a positive newly filled quantity leaves local `filled_quantity` and inventory unchanged and lets synchronization retry with the existing backoff; it does not fabricate a fallback fee.
- Each persisted live fill uses a deterministic order-scoped identifier, for example `<client_order_id>-trade-<trade_id>`, as `exchange_fill_id`. A bare venue trade ID is not unique across accounts, symbols, or exchanges; the existing `(exchange, exchange_fill_id)` unique index would otherwise let `ON CONFLICT DO NOTHING` silently discard another bot's fill. No schema migration is needed; the existing unique index and columns cover this scoped identifier.
- An order that already has legacy synthetic `<client_order_id>-<filled_quantity>` fills and now receives trade-sourced fills SHALL fail closed with a reconciliation conflict/pause rather than double-apply inventory under both identifier schemes. Operators close or cancel open orders before deploying this path.
- The configured `fee_rate` fallback remains only when the venue trade/order genuinely omits a fee. Existing proration by cumulative filled quantity is removed for trade-sourced fills; each trade carries its exact quantity and fee.

Alternative considered: request `newOrderRespType=FULL` only. Rejected because limit orders usually rest and are filled later; the later order-sync/cancel paths still lack commission detail. Order-level aggregate lookup was also rejected because mixed partial fills and multiple fee assets cannot be represented reliably as one prorated fee.

### 2. Base-asset fees apply in the shared execution kernel

Extend `execution.Fill` with `BaseFee decimal.Decimal` alongside `QuoteFee`. `BuildLiveOrderChange` maps the venue fee by asset using the bot's canonical base and quote assets:

- fee asset equals quote -> `QuoteFee = fee`, `BaseFee = 0`
- fee asset equals base -> `BaseFee = fee`, `QuoteFee = 0`
- third asset or empty/unrecognized asset -> both zero; fee and currency remain recorded on the fill row for audit

`Portfolio.Apply` applies the fee rules in one place so live, paper, and replay keep parity:

- **Buy with base fee:** base inventory receives `quantity - baseFee` (reject/fail if that would be non-positive or if the resulting base inventory would be non-positive); quote decreases by `price * quantity` plus any quote fee; average entry is `(oldAverageEntry * oldBase + price * (quantity - baseFee)) / (oldBase + quantity - baseFee)`, so the net received base is valued at the fill price rather than the gross notional; realized P&L decreases by `quoteFee + baseFee * price`; `fees_paid` increases by the same quote-equivalent amount.
- **Sell with base fee:** base inventory decreases by `quantity + baseFee` and must not go negative; quote increases by `price * quantity - quoteFee`; realized P&L increases by `(price - averageEntry) * quantity - quoteFee - averageEntry * baseFee`; `fees_paid` records `quoteFee + baseFee * price` as the reported fee at fill price. Buys therefore reduce realized P&L at fill-price value, while sells reduce realized P&L at average-entry cost and report fees paid at fill-price value.
- **Quote fee:** unchanged from current behavior.
- **Third-asset fee:** recorded only; no base/quote inventory, realized P&L, or `fees_paid` change.

This mirrors the historical live-correctness intent (base fee is a quantity reduction, not a quote conversion) while keeping the current third-asset policy. Base fees therefore reduce the available base immediately and are reflected in average entry/realized P&L without double counting.

### 3. Live sell sizing caps to available base

Before a live sell intent is persisted or submitted:

1. Compute local unreserved base: `bot.Base - reservedSell`, where `reservedSell` includes existing open sells and sells placed earlier in the same placement batch.
2. Obtain the exchange free base balance for the sell side (lazily once per placement batch when a sell is considered). Treat the venue free balance as an upper bound only: `exchangeAvailable = freeBaseSnapshot - sellsPlacedInBatch`. Never use the venue balance to increase local inventory.
3. Set `sellQuantity = truncateDown(min(localAvailable, exchangeAvailable), rules.AmountStep, rules.AmountPrecision)`.
4. Re-check `MinAmount` and `MinNotional` on the capped quantity. Skip without a rejected order or risk event when below venue minimums.
5. Persist and submit the capped quantity as the intent's quantity so retries and persisted order rows match the submitted order.

If the balance lookup fails, the placement pass fails closed for sells (defers them) rather than submitting an unbounded quantity. The grid's strategy intent remains based on the gross filled quantity; only the live submitted quantity is capped, so `FillEvent.Quantity` and paper/replay behavior stay unchanged. Remaining base below the venue step or minimum notional remains dust, consistent with the documented manual-flatten rule.

Alternative considered: deferring every oversized sell. Rejected because the expected grid cycle after a base-fee buy would stall indefinitely with inventory stuck. Capping keeps the cycle closing while never submitting more base than is free.

### 4. Keep rejection safety explicit

The existing insufficient-balance path already marks the order `rejected`, records `risk.live_order_rejected` and `exchange.failure_threshold`, pauses with `tick_failure`, and cancels open orders. Keep that path unchanged and add a regression test proving no phantom open order remains. The cap is a prevention layer, not a replacement for venue rejection handling.

## Risks / Trade-offs

- [Venue trade endpoint lag/eventual consistency] -> Do not apply the fill or fall back to the configured rate while trade details are unavailable; leave local filled quantity unchanged and retry through order sync. Explicit zero commission remains zero.
- [Shared exchange account free balance is not attributable to one bot] -> Use venue free base only as an upper bound on a sell; local ledger and reserved sells remain authoritative, and inventory is never increased from the shared balance.
- [Capped sells leave dust or change order quantity vs strategy intent] -> Expected trade-off. Dust stays below venue minimums; strategy fill events still use gross fill quantity, and tests cover the capped sell and below-minimum skip.
- [Extra private API calls for fills] -> Trade lookup is performed only for orders with a newly observed fill/unapplied trade, not for every open order; existing rate-limit/backoff handling applies. Balance lookup is lazy and limited to placement passes considering sells.
- [Historical synthetic fill IDs] -> Existing rows remain readable, but a trade sourced from a pre-upgrade partially filled order will not collide with its legacy `<client_order_id>-<filled_quantity>` fill and could be applied a second time; fail closed on that mixed-identifier case and stop/cancel open live orders before deploying this path.
- [Accounted base fee on a sell uses average-entry basis in realized P&L] -> Documented formula and focused tests prevent accidental double counting of the fee.

## Migration Plan

1. Implement exchange trade lookup, execution base-fee accounting, live fill persistence, and sell bounding behind unit/integration tests.
2. Update `docs/risk.md`, `docs/engine.md`, and `docs/exchanges.md` where they state base-asset fees leave inventory unchanged.
3. Before deploying the trade-sourced path, stop all live bots and cancel or archive open orders so no pre-upgrade partially filled order is reconciled under both legacy and trade-scoped fill IDs. Deploy only as a new image tag; keep `TRADING_LIVE_ENABLED=false` and the production gate closed until verification completes.
4. Before re-canary, repeat all 11 Binance testnet drills on the exact new tag (including partial fill), hard-reset to fresh production baseline, rebootstrap, run authoritative `live:preflight --pre-enable`, record a new named go-live decision, run final default preflight, then start a new canary.
5. Rollback is the existing kill-switch/rollback procedure: keep the gate closed, revert to the prior image tag only after cancelling open orders, and never re-enable live on the broken tag.
