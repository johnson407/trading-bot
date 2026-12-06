# Tasks

## 1. Schema, model, and engine load

- [x] 1.1 Add `database/migrations/2026_12_06_000100_add_operator_canceled_at_to_grid_levels_table.php` with a nullable `operator_canceled_at` timestamp on `grid_levels` and a `down` method that drops it. Verify the migration runs against the test database and the column exists.
- [x] 1.2 Update `app/Models/GridLevel.php` with the new property, fillable entry, and datetime cast. Verify with `php -l` and the PHPStan run in 6.3.
- [x] 1.3 Add `OperatorCanceled bool` to the runtime `GridLevel`, select `(operator_canceled_at IS NOT NULL)` in `activeGrid`, and include the same boolean in the Postgres `loadGrid` JSON aggregation. Verify with `go test ./internal/runtime ./internal/store/postgres` (compile and any non-DSN tests).

## 2. PHP single-order cancel boundary

- [x] 2.1 Change `app/Actions/CancelBotOrder.php` so live and paper bots both publish `order.cancel`; remove the live `CancelOrder` branch and the now-unused dependency. Verify cross-bot and terminal-order behavior with `php artisan test --filter=BotOrderCancelTest`.
- [x] 2.2 Update `tests/Feature/BotOrderCancelTest.php`: replace the live direct-exchange test with a live engine-command test that asserts one `order.cancel`, the order remains open, and `FakeExchangeClient::cancelCalls` is empty. Run the focused test and verify it passes.
- [x] 2.3 Run `OrderCancellationTest`, `KillSwitchTest`, and `BotActionsTest` to confirm the emergency `CancelOrder`/`CancelBotOrders` path and start/stop behavior are unchanged.

## 3. Engine cancel semantics and operator marker

- [x] 3.1 Update `Runtime.cancelOrder` to run under `withBotLock`, require a confirmed live cancellation, and write the live snapshot plus level marker in the store's `ApplyLiveCancel` transaction (paper and live-not-found fall back to the local marker transaction). Add tests for an unconfirmed live cancel and a duplicate terminal retry, asserting errors/no marker and marker preservation. Run the focused runtime tests.
- [x] 3.2 Add a user-scoped helper that clears `operator_canceled_at` for the bot's active grid owned by the command user and call it from `reconcilePaperState`, `resetStrategyState`, `applyStatus` when it clears `strategy_reset_pending`, and `applyDesired` when it clears `strategy_reset_pending`; clear the marker before the pending flag or in the same transaction. Add tests that paper reconcile, command reset, and scheduler-completed reset clear the marker, a failure-injection leaves the pending flag set, a cross-user reset cannot clear the marker, and plain stop/start does not clear it.
- [x] 3.3 Add the shared operator-disarmed sequence helper and skip those sequences in paper `Runtime.placeOrders` and live `LiveExecutor.place`. Add a paper and a live test that cancel one order, run later ticks, and assert no replacement at that level.
- [x] 3.4 Update `TestLiveRejectionAndNewGeneration` to assert no replacement after an operator cancel, then clear the marker explicitly with `UPDATE grid_levels SET operator_canceled_at = NULL WHERE grid_id = ... AND sequence = ...` before checking the generation bump. Add a gate-closed live cancel test that still cancels and places nothing. Run the focused runtime tests.

## 4. Non-operator and take-profit regressions

- [x] 4.1 Add regression tests that a safety pause/start, stop/start, kill-switch/start, capital-only reconcile, and stale-pause auto-resume re-place orders at levels canceled by those non-operator paths. Use a safety pause (`pause()`/stale/risk), not the user pause command, so `cancelOpenOrders` runs. Verify all pass.
- [x] 4.2 Add an operator-canceled take-profit test: cancel the sell placed after a buy fill, verify the canceled sell level stays unplaced, the buy level stays disarmed, and inventory is not auto-sold. Verify it passes.

## 5. Documentation

- [x] 5.1 Update `docs/engine.md` command table and narrative: `order.cancel` cancels one order and sets the operator-disarm marker; single-order live cancel is engine-owned; Laravel's local path is only the kill-switch/stop emergency. Fix lines 176-179 and add a sentence to the reconcile section around line 284 that a running-paper reconcile clears `operator_canceled_at` for the active grid.
- [x] 5.2 Update `docs/runtime.md` both the single-order bullet (112-113) and the narrative sentence at 131-132 so single-order cancellation is engine-owned for paper and live and later ticks do not replace an operator-canceled level.
- [x] 5.3 Update the Cancel recipe in `docs/live-trading.md` to state that the engine marks the level operator-canceled and later ticks do not replace it until a rebuild, a running-paper reconcile, or a reset; a plain stop/start preserves the cancel. State that a canceled take-profit sell is not auto-liquidated. Keep the exact phrase "no replacement order" required by `LiveTradingDocsTest`. Run `php artisan test --filter=LiveTradingDocsTest` and verify it passes.
- [x] 5.4 Update `docs/deployment.md` upgrade and rollback guidance: run the `operator_canceled_at` migration from a one-off new application container while the old app/engine serve, deploy the new engine, then the new app; keep live bots stopped or the gate closed during the window. Note that the previous image does not honor the marker after rollback and name the safe rollback order. Verify the documented sequence matches the deployment section.

## 6. Verification

- [x] 6.1 Run the full PHP suite with the documented environment overrides (`composer test`) and verify it passes.
- [x] 6.2 Run `RUNTIME_TEST_DSN=postgres://... go test ./...` from `engine/` (or rely on the CI tests job, which sets `RUNTIME_TEST_DSN`). Confirm the new runtime integration tests ran rather than skipped.
- [x] 6.3 Run `phpstan analyse` and `pint --dirty`; verify no errors or formatting changes remain.
- [x] 6.4 Run `npm run build` and `npm run test:js`; verify both pass.
- [x] 6.5 Review the final diff for safety: the migration is forward-only and has a working `down`; the app-first migration ordering and rollback caveat are documented; no live gate, credential, or risk changes; no Laravel direct exchange path remains for single-order cancellation; non-operator cancellations never set the marker.

## Workflow follow-up

- Review the change and implementation before merging.
- Apply the `operator_canceled_at` migration with the new application image before starting the new engine image; verify the engine's `loadGrid` succeeds on the new tag.
- Build a new image tag. Because this changes live-order cancellation, the exact-tag rule requires all eleven testnet drills on that tag before any canary.
- Archive the change after review, verification, and the required drill evidence are complete.
