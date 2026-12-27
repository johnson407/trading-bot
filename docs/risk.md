# Risk Controls

Risk checks are enforced by the Go trading engine, not just the dashboard. Strategies return order intents; only the engine may turn an intent into an order, and every intent passes through its risk guard.

## Limits

Limits are resolved in this order:

1. A bot-scope `risk_limits` row for the bot.
2. A user-scope `risk_limits` row for the bot owner.
3. Application defaults from `config/risk.php`.

| Setting | Config key | Default |
| --- | --- | --- |
| Maximum position notional | `risk.defaults.max_position_notional` | 1000 |
| Maximum open orders | `risk.defaults.max_open_orders` | 20 |
| Daily loss limit | `risk.defaults.daily_loss_limit` | 100 |
| Loss window | UTC calendar day | midnight UTC |

The maximum position notional and daily loss limit are quote-denominated scalars. Each bot compares its projected notional and daily loss in that bot's own quote asset against the limit; the value is never converted between assets. A `BNB/BTC` bot with a maximum position notional of `0.5` is capped at `0.5` BTC, not `0.5` USDT. Position notional is projected as `abs(base_inventory) * price` plus the remaining notional of every pending, open, or partially-filled buy, then plus the new buy notional or minus the new sell notional, floored at zero. An order is blocked when the projection exceeds the notional limit, or when open orders plus the new order exceed the open-order limit.

A paper sell is blocked with `risk.insufficient_inventory` when its quantity exceeds the base inventory that is not already reserved by open sell orders. A quote-only bot therefore places only buys until a buy fills and funds the paired sell; paper mode never reaches the negative-inventory pause by design. Insufficient inventory is an expected deferral, not an incident, so the check records no risk event; it is re-evaluated on the next tick. The risk decision, existing-order lookup, and order creation run inside a transaction that holds the bot row lock, so two concurrent ticks cannot both reserve the same base inventory.

For a live sell, placement caps the submitted quantity to the lesser of local unreserved base after fees and the venue's free base minus sells placed earlier in the same placement batch. The capped quantity is floored to the venue amount step and skipped without a rejected order when it falls below the venue minimum amount or notional. A positive capped sell skipped below the venue minimums is an expected deferral, not a critical `risk.invalid_order` event; it records an aggregated, five-minute-throttled warning `order.sell_deferred` activity entry with the deferred count and reason breakdown. A cap that rounds to zero stays a silent deferral. A sell intent that was already below venue minimums without being reduced by the cap remains an invalid order. If the venue free base balance cannot be read, live sells are deferred for that placement pass and the lookup error is recorded; a buy may still be placed.

New bots do not receive a bot-scope row, so the account-wide limits apply immediately. **Settings > Risk limits** (`risk-limits.edit`) edits the user-scope row; a bot-scope row, when one exists, still overrides it. The account-scope form stays neutral: it states that each numeric limit is applied separately in each bot's quote asset and does not display a single asset label or convert between assets. Per-bot risk summaries on the bot detail page label that bot's quote asset.

## Daily loss

The Go runtime's daily-loss check runs for each running bot and the account as a
whole (see [runtime.md](runtime.md)). A loss is the positive difference between
the start-of-day realized P&L baseline and the current realized P&L, plus
optional unrealized P&L at the current mark.

- The baseline resets at the first evaluation after UTC midnight: `day_start` becomes the new day and `day_start_realized_pnl` captures the bot's realized P&L at that moment.
- A bot without a bot-scope override stores its own baseline in its settings instead of mutating the shared user row.
- A per-bot breach pauses that bot and cancels its pending, open, and partially-filled orders.
- A global breach pauses all of the user's active bots and cancels their open orders.
- Archived bots are excluded from per-bot evaluation and order placement. Their
  realized P&L and residual balances still count in the account-wide daily-loss
  and equity aggregates, because archiving does not close the position.
- A paused bot is never resumed by the day's loss monitor. The startup-only
  stale-tick recovery does not apply to a daily-loss, risk, protective-exit, or
  kill-switch pause.
- Baseline reads fail closed. If the account realized P&L, an existing
  account-scope rollover baseline, or a per-bot baseline cannot be read or
  persisted, the tick records an error and places no orders instead of treating
  the loss as zero. A failed rollover keeps the previous baseline and retries
  on the next tick; it never stores zero. A user with no account-scope row uses
  the default account limit and the current realized total as an in-memory
  baseline for that tick, with no persisted account baseline.

## Protective exits

Each bot can carry optional stop-loss, take-profit, and range-exit rules. They are configured per bot on its detail page and are evaluated by the engine on every running tick after the latest mark price is stored and before the daily-loss check and strategy logic. Null or blank fields disable a rule.

| Rule | Trigger |
| --- | --- |
| Stop-loss | Mark price at or below `average_entry_price * (1 - stop_loss_percent / 100)` |
| Take-profit | Mark price at or above `average_entry_price * (1 + take_profit_percent / 100)` |
| Range exit | Mark price at or below `range_low`, or at or above `range_high` |

Stop-loss and take-profit require positive base inventory and a positive average entry price. A range exit works without inventory and may use only one bound. When several rules match on the same tick, precedence is stop-loss, then take-profit, then range exit, and only one trigger is recorded.

A trigger pauses the bot, cancels its pending, open, and partially-filled orders, records a risk event, and writes a `bot.exit_guard_triggered` activity row. The bot's base and quote inventory are never changed: there is no market order, liquidation, or automatic resume. Exit is manual, and a resumed bot that is still beyond its threshold pauses again on its next tick.

A cancellation failure during the exit is recorded as `risk.cancel_failed` and does not prevent the pause. Trigger events are `risk.stop_loss_triggered` (critical), `risk.take_profit_triggered` (warning), and `risk.range_exit_triggered` (warning); the alert catalog mirrors those severities, so stop-loss reaches email while take-profit and range exits stay in the in-app inbox.

## Manual liquidation on safety pauses

Every automatic safety pause is cancel-only. The covered causes are daily loss, protective exit, exchange failure threshold, repeated tick failure, stale tick, a closed live-trading gate, reconciliation conflict, strategy stop, unsupported exchange, an off-market grid center, and the kill switch. For every cause the engine:

- cancels pending, open, and partially filled orders;
- submits no market, liquidation, or compensating order;
- leaves base and quote inventory unchanged.

If a live cancellation fails, the affected order remains open and the engine records a cancellation-retry marker so the next reconciliation retries it. The policy is still cancel-only: it never substitutes a market, liquidation, or compensating order.

An off-market center guard pauses with `grid_off_market` before the first ladder of a fresh or reset bot, and on start/resume when an initialized ladder's current center is at least 10x from a fresh stored mark. It writes one `risk.grid_off_market` event with the center, market, and ratio; the bot remains paused until an operator explicitly starts it.

A partial fill that races the cancel keeps its filled quantity in inventory; the unfilled remainder is canceled and retained. Inventory changes only when an exchange fill is applied, never because a bot paused.

The engine has no automatic liquidation path. The operator flattens any remaining inventory manually by following [the manual flatten procedure](live-trading.md#manual-flatten): verify the exchange free balance, place limit orders only, confirm final balances and zero open orders, and record the evidence.

## Kill-switch

Laravel writes `desired_status=paused` for every non-stopped active bot owned by
the user and publishes one `kill_switch` command. Archived bots are excluded. The
engine pauses each bot and cancels its orders. If the heartbeat is missing/expired
or publishing fails, Laravel immediately cancels open orders on the user's live
bots through `CancelBotOrders`. A failure on one order is recorded as a
`risk.kill_switch_cancel_failed` risk event and reported in the result; other
orders and bots continue. This is the emergency control for live trading and it
does not wait for a tick.

## Live-mode prerequisites

Live trading requires all of the following:

- `TRADING_LIVE_ENABLED=true` in the environment (`config('trading.live_enabled')`). The default is `false`.
- The bot mode is `live` and an explicit, non-revoked exchange credential owned by the user matches the bot's exchange.
- The start request confirms `<bot name> on <exchange>` exactly.
- The credential's free quote-asset balance covers the bot's `capital_allocation` at start time.
- The Go engine rechecks the gate, kill switch, status, open-order cap, exposure,
  available inventory, and exchange precision immediately before every live
  place. A blocked place records a risk event; an expected sell deferral with no
  base inventory is not an error.

Credential changes are safety-gated too. A credential cannot be rotated,
flipped between testnet and real, or revoked while a live bot using it is
active, or while a stopped bot still has pending, open, or partially filled
orders. Do not change a stopped live bot's bound credential after it has fills:
create a new bot for the replacement credential instead, because its stored
inventory would otherwise be applied to a different account.

The first live rollout target is Binance testnet. Testnet uses
`https://testnet.binance.vision` and refuses a custom relay that could rewrite
the request to production. MAX is adapter-tested with fakes only in this change.
Production real-money live trading requires Johnson's explicit yes for that
exact action.

Paper mode is the default and never sends private exchange orders. There is no silent fallback from live to paper; a live failure pauses the bot and records the error.

## Risk events

Risk events are queryable per bot and per user, newest first. Important types include `risk.position_limit`, `risk.invalid_order`, `risk.open_order_limit`, `risk.daily_loss_limit`, `risk.kill_switch_cancel_failed`, `exchange.failure_threshold`, `risk.stop_loss_triggered`, `risk.take_profit_triggered`, `risk.range_exit_triggered`, `risk.cancel_failed`, `risk.live_cancel_failed`, `risk.stop_cancel_failed`, `risk.live_trading_disabled`, `risk.live_start_refused`, and `risk.live_order_rejected`. Each event stores severity, message, and JSON context.

Invalid orders are aggregated per placement attempt: one `risk.invalid_order` event records `orders_skipped` and a `reasons` breakdown instead of one event per skipped order. Expected capped-sell deferrals below venue minimums are excluded from that event and appear only as `order.sell_deferred` warning activity. Repeats for the same bot and event type are suppressed for five minutes, like position-limit blocks.

## Fees

Every fill records a fee. For live fills, the runtime retrieves venue trade records for each filled order and persists each trade once under an order-scoped fill identifier with the trade's reported fee amount and fee asset, so partial syncs and restarts do not double-charge. When the venue reports no fee, the bot's configured `fee_rate` is applied to the filled notional in the quote asset. An explicitly reported zero stays zero, and a negative fee is credited as a rebate. If trade lookup fails or returns no trade for a newly filled quantity, local filled quantity and inventory remain unchanged, no fallback fee is fabricated, and a later synchronization retries.

A fee charged in the bot's quote asset reduces quote inventory, realized P&L, and increases `fees_paid` (for `BNB/BTC`, that asset is `BTC`). A fee charged in the base asset reduces base inventory: buys receive `quantity - fee` and sells dispose `quantity + fee`. It reduces realized P&L at fill-price value on buys and average-entry cost on sells, and increases `fees_paid` at fill-price value. A fee in a third asset (for example BNB) is recorded with its currency on the fill only: the engine does not invent a quote conversion for it and does not change base or quote inventory, realized P&L, or `fees_paid`. A fee amount reported without a fee asset is recorded with an empty fee currency and does not change inventory, realized P&L, or `fees_paid`.

## Balance synchronization

Migration `2026_11_21_000100_remove_bot_scope_risk_limit_shadows` removes legacy auto-created bot-scope risk rows so the user-level limits apply again. Explicit per-bot overrides are still available through `RiskLimitService::updateForBot`.

Live inventory is updated from exchange order snapshots as fills and partial
fills reconcile. The engine does not yet refresh a whole-account balance into a
live bot on every tick: when shared-account balance sync lands it must refresh
only when a single live bot uses that credential, and record
`bot.balance_sync_skipped` with `reason: shared_account` instead of guessing
per-bot attribution.
