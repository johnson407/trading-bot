# Proposal

## Why

The live cancel drill failed on image `sha-42ec750`: cancelling one resting order from the dashboard canceled the exchange order, but the engine placed a replacement at the same level on its next tick (issue #62). The Laravel `CancelBotOrder` live branch bypassed the engine and went straight to the exchange, so the engine never learned that the level was operator-canceled. The engine's `order.cancel` handler cancels the order, but the placement path ignores operator intent and re-opens the level. This blocks go-live because the runbook requires no replacement order after a user cancellation.

## What Changes

- Publish the engine's existing `order.cancel` command for user single-order cancellations of both paper and live bots. Remove the live-only Laravel exchange branch from `CancelBotOrder`; keep `CancelOrder`/`CancelBotOrders` unchanged for the documented kill-switch and stop emergency path.
- Add a nullable `grid_levels.operator_canceled_at` timestamp as the engine-authoritative operator-disarm marker. Only the `order.cancel` handler sets it. Paper and live placement skip operator-marked levels so later ticks do not re-create the order.
- Non-operator cancellations (pause, stop, kill switch, reconcile cleanup, strategy, grid replacement, and exchange-side cancellation) SHALL NOT set the operator marker.
- Clear the marker through a grid rebuild, a running-paper reconcile, or an explicit strategy reset. A plain stop/start does not clear it.
- Make the engine cancel confirmation atomic and explicit: write the order and level state in one transaction, check both errors, and require a confirmed live cancellation before recording the cancel or setting the marker.
- Update operator documentation and add regression coverage for the PHP command boundary and the Go post-cancel tick behavior. Add one forward migration.

## Capabilities

### New Capabilities

<!-- None. -->

### Modified Capabilities

- `bot-runtime`: user single-order cancellation is engine-owned for paper and live bots; the engine cancels the order and, for live orders, confirms it with the venue. It records the cancellation and, when a level exists, sets the operator-disarm marker.
- `grid-trading`: an operator-disarmed grid level SHALL NOT receive a replacement order on later ticks until the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset. Non-operator cancellations do not disarm the level.

## Impact

- PHP: `app/Actions/CancelBotOrder.php`, `tests/Feature/BotOrderCancelTest.php`, a new `grid_levels` migration, and `app/Models/GridLevel.php`. The emergency `CancelOrder` and `CancelBotOrders` paths are unchanged.
- Go runtime: `engine/internal/runtime/runtime.go`, `engine/internal/runtime/tick.go`, `engine/internal/runtime/liveexecutor.go`, `engine/internal/runtime/bot.go`, `engine/internal/store/postgres/store.go`, plus runtime integration/unit tests.
- Docs: `docs/engine.md`, `docs/runtime.md`, `docs/deployment.md`, and the cancel section of `docs/live-trading.md`.
- Persistence: one forward migration adds `grid_levels.operator_canceled_at` (nullable timestamp). The `down` method drops it. Existing `grid_levels.state` values are unchanged. Run the migration with the new application image before the new engine image starts.
- Safety: no live gate, credential, risk-check, or emergency-cancel behavior changes. The fix does not enable live trading.
