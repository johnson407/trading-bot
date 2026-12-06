# Design

## Context

See `proposal.md` for the failure that motivates this change.

The current boundary is split:

- `app/Actions/CancelBotOrder.php` publishes `order.cancel` for paper bots but calls `CancelOrder` directly on the exchange for live bots.
- The engine's `Runtime.cancelOrder` handles both modes, but it writes the order status and the grid level in separate autocommit statements and ignores the level-write error. It also ignores the `canceled` boolean returned by `cancelLiveOrder`.
- The engine writes `grid_levels.state = 'canceled'` from many paths: operator cancel, pause/stop/kill-switch cancellation, reconcile cleanup, strategy cancellation, grid replacement, and live sync. That state is also never cleared except by creating a new grid. It is therefore not an operator-only signal.
- Paper `Runtime.placeOrders` and live `LiveExecutor.place` skip open orders by sequence/price only. They do not inspect any operator cancellation marker, so the strategy can re-emit the level and the engine places a replacement on the next tick.
- `CancelBotOrders`/`CancelOrder` remain the documented kill-switch and stop emergency path when the engine is unavailable or publish fails.

## Goals / Non-Goals

**Goals:**

- Make user single-order cancellation engine-owned for both paper and live bots.
- Record an operator-only disarm marker that survives later ticks and engine restarts.
- Keep the ladder usable after safety pauses, stops, kill switches, reconcile, and auto-resume; only the operator cancel disarms a level.
- Require a confirmed live cancellation and make the order/level writes atomic and error-checked.
- Preserve the emergency kill-switch/stop fallback, live gate, credential checks, and risk behavior.
- Cover the PHP command boundary, Go post-cancel behavior, non-operator re-placement, and live cancel failure with regression tests.

**Non-Goals:**

- Changing the kill-switch or stop emergency paths, or adding a new Laravel fallback for single-order cancellation.
- Reusing or changing the meaning of the existing `grid_levels.state` values.
- Adding a per-level re-arm UI or a new level state.
- Re-running the NAS testnet drills in this change; that remains a release step after the new image is built.
- Changing order placement validation, live gating, or risk limits.

## Decisions

### 1. Publish every single-order cancellation to the engine

`CancelBotOrder` SHALL always publish `order.cancel`; the live-only `CancelOrder` branch and the stale "engine cannot cancel live orders" comment are removed. The controller's existing "Order cancellation queued." response then applies to both modes, and the order row remains unchanged until the engine processes the command.

**Why:** the engine already owns live placement and cancellation, already validates command ownership and idempotency, and already has the live cancel implementation. Two writers (Laravel and the engine) caused the race in the drill.

**Alternatives considered:**

- Keep the Laravel live cancel and add a separate disarm command: rejected because it keeps two exchange writers and introduces a race between the direct cancel and the engine tick.
- Require pause/stop before a single-order cancel: rejected because it is a much heavier operator action for a routine operation.

### 2. Add a dedicated `operator_canceled_at` level marker

Add a nullable `grid_levels.operator_canceled_at` timestamp. The marker means "an operator canceled this level's order"; it does not replace the existing `state` column.

- Only the operator cancel path sets it. Paper cancels set it in `Runtime.cancelOrder`'s transaction; a confirmed live cancel sets it in the live store's exchange-snapshot transaction (`ApplyLiveCancel`), so a retry cannot lose the marker.
- Paper and live placement skip a level when the marker is non-null.
- A new grid inserts levels with a null marker.
- `reconcilePaperState`, `resetStrategyState`, `applyStatus` when it completes a pending `strategy_reset`, and `applyDesired` when it completes a pending `strategy_reset` clear the marker for the bot's active grid. A live order sync or engine restart does not clear it.
- A plain stop/start without a rebuild, running-paper reconcile, or strategy reset preserves the marker.

**Why:** `grid_levels.state = 'canceled'` is already written by every other cancellation path and is never cleared except by a new grid. Reusing it would permanently disarm levels after pause, stop, kill-switch, reconcile, strategy cancellation, and exchange-side cancellation, breaking resume, auto-resume, and reconcile. A dedicated marker is durable, operator-specific, and rollback-compatible because older images ignore a new nullable column.

**Alternatives considered:**

- Reuse `canceled` and stop writing it from non-operator paths: rejected because it changes the meaning of an existing state across many call sites and is easy to miss during future changes.
- Add a new `operator_disarmed` state: rejected because it requires PHP enum/UI changes and changes the meaning of the state column; a separate column keeps the existing state machine intact.

### 3. Make the operator cancel atomic and confirmation-gated

`Runtime.cancelOrder` SHALL run under `withBotLock` to serialize with a tick. It SHALL:

1. Load the order and its grid level.
2. For a live order, call `cancelLiveOrder` and require `canceled == true`; if it returns false or an error, return an error and do not write a canceled status or the operator marker. Preserve any exchange snapshot or fill that `cancelLiveOrder` already applied; the local order and level must reflect the exchange snapshot, including a fill that raced the cancel.
3. For a live order, the store writes the order snapshot, any racing fill, and `operator_canceled_at = now()` in one transaction. For paper, mark the order canceled and the level marker in one transaction; for a live not-found result, the local cancel/marker transaction is the fallback.
4. Check every statement result and commit before recording the operator activity.
5. If the order is already terminal (no open row), make no change.

**Why:** the separate autocommit writes and ignored level error allow a tick to observe the order canceled while the level is still armed, which is the same failure the drill exposed. The `cancelLiveOrder` boolean prevents recording a local cancel and disarming the level when the venue has not confirmed the cancel.

**Alternatives considered:**

- Keep the separate statements and add a retry: rejected because the command could still be acknowledged with the marker unset and the next tick could re-place.
- Add a bot lock only: rejected because the level write must still be error-checked and atomic with the order status.

### 4. Skip operator-marked sequences in both placement paths

Add `OperatorCanceled bool` to the runtime `GridLevel` model. Load it as `(operator_canceled_at IS NOT NULL)` in `activeGrid` and in the Postgres `loadGrid` JSON aggregation. Add one shared helper that builds the set of operator-disarmed sequences.

Paper `Runtime.placeOrders` and live `LiveExecutor.place` check that set alongside the existing open-order checks. The command path marks the level by level ID, not by sequence, so a replacement grid cannot be disarmed accidentally.

`applyCancels` is deliberately unchanged: strategy cancellations are not operator cancellations and must not set the marker. Existing strategy and grid-replacement behavior remains as-is.

### 5. Clear the marker on rebuild, paper reconcile, and reset

A new grid gets fresh levels with a null marker. Add a helper that clears `operator_canceled_at` for the bot's active grid owned by the command's user, and call it from:

- `reconcilePaperState`, after cancelling orders and resetting strategy state;
- `resetStrategyState`'s non-reconcile branch;
- `applyStatus` when it completes a pending `strategy_reset`;
- `applyDesired` when it completes a pending `strategy_reset`.

Clear the marker before clearing the pending flag, or include both writes in the same transaction, so a failed marker clear leaves the pending flag set and the command, start, or scheduler pass retries the whole reconcile/reset. A live order sync or engine restart does not clear it. A plain stop/start does not clear it.

### 6. Tests and documentation

- PHP: change the live `BotOrderCancelTest` expectation from a direct exchange cancel to one `order.cancel` command with the order left open and no exchange call. Keep the paper and terminal-order cases, and keep the emergency `OrderCancellationTest`/`KillSwitchTest` behavior.
- Go: add a live and a paper regression test that cancels one order, runs later ticks, and asserts no replacement appears. Add an unconfirmed live cancel test that asserts an error and no marker. Add non-operator regressions for safety pause/start, stop/start, kill switch/start, capital-only reconcile, and stale-pause auto-resume; each must place again. Add a gate-closed live cancel test and an operator-canceled take-profit test. Update `TestLiveRejectionAndNewGeneration` to assert no replacement after an operator cancel and to clear the marker explicitly before checking generation bumping. Add a scheduler-completed strategy-reset test, a marker-clear failure-injection test, a duplicate-cancel retry assertion, and a cross-user marker-clear test.
- Docs: update `docs/engine.md`, `docs/runtime.md`, `docs/deployment.md`, and the cancel recipe in `docs/live-trading.md` to state that single-order cancellation is engine-owned, the level marker is operator-only, a canceled take-profit sell is not auto-liquidated, and the migration must run before the new engine starts.

## Risks / Trade-offs

- **An operator cancel survives a plain stop/start** → Intended and documented. Operators re-arm through a grid rebuild or strategy reset; paper bots can also re-arm through a running-paper reconcile.
- **Running-paper reconcile clears the marker** → A capital-only reconcile re-arms the ladder. This matches the existing paper reconcile behavior of resetting strategy state and is explicitly covered by a regression test. Live order sync and engine restart do not clear it.
- **Marker is a new column** → Forward-only migration; the previous image ignores the nullable column but does not honor the marker, so a rollback may re-place at operator-canceled levels. The test database must run the migration.
- **Cancel waits behind an in-flight tick** → `withBotLock` can add latency to a single-order cancel. This is bounded by the tick timeout and the UI already says the cancel is queued.
- **Unconfirmed live cancel** → The order remains armed and the command returns an error for retry; the dashboard does not receive a false canceled state. This is safer than recording a cancel the venue did not confirm.
- **New live-order image** → the exact-tag rule requires all eleven testnet drills on the new tag before any canary. The change itself does not enable live trading.

## Migration Plan

Add one forward migration for `grid_levels.operator_canceled_at` (nullable timestamp) and its `down` method to drop it. Run the migration from a one-off new application container while the old app and engine serve, deploy the new engine, then deploy the new application image; keep live bots stopped or the live gate closed during the window. Follow the sequence in `docs/deployment.md`, then re-run the full testnet drill matrix on the new tag under the exact-tag rule. Do not enable live trading or use real credentials as part of this change. Rollback redeploys the previous image; the nullable column is ignored by the older code. The previous image does not honor the marker and may re-place at operator-canceled levels on its next tick. If a canceled level must stay unplaced after rollback, keep the bot stopped or kill-switched until the forward image is redeployed, or rebuild/reset the grid after rollback.
