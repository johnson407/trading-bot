# Tasks

## 1. Pin current behavior

- [x] 1.1 Pin the full mapping table before switching call sites. Add missing cases:
  - page 404 for missing/foreign/deleted/pending/unsupported/exchange-not-allowed/invalid-symbol;
  - preview and store 404 for foreign/deleted;
  - preview and store 422 on `source_backtest_run_id` for incomplete/unsupported, with the exact current messages;
  - preview and store 422 on `exchange` when the snapshot exchange is outside `trading.exchanges` (must not 404);
  - store 422 on `mode` for live+completed and live+incomplete;
  - resource `can_create_bot === false` for guest/not-owner/not-completed/unsupported/exchange-not-allowed/invalid-symbol and for a run-column `strategy_key` outside `StrategyRegistry`;
  - preview ignores an owned `bot_id` supplied alongside a source run.

  Verify `BacktestToBotTest`, `BacktestToBotUiTest`, `BacktestBotResourceTest`, `BacktestDashboardTest`, and `BacktestSweepDashboardTest` pass.

## 2. Source component

- [x] 2.1 Add `App\Services\Backtest\BacktestBotSourceResult` and `BacktestBotSourceReason` with a unit test covering guest, not-owner, not-completed, unsupported snapshot, and usable results; verify the test passes.
- [x] 2.2 Add `App\Services\Backtest\BacktestBotSource` with `find`, `evaluate`, and `canCreate`, delegating snapshot rules to `BacktestBotPrefill`; verify the service test covers owner-scoped lookup, derived values, exchange allowlist, `canCreate` not deriving values, and the run-column strategy check.

## 3. Adopt the component

- [x] 3.1 Switch `BotController::create` to the source component while preserving 404 for ineligible sources and the current `sourceRun`/`initial` payload; verify `BacktestToBotUiTest` passes.
- [x] 3.2 Switch `PreparesSourceBacktestBot` to the source component, keeping the ordering (`find` → live-mode guard → eligibility), the preview-only `bot_id = null` clearing, the non-empty name override, preset/live clearing, the `bool` return contract, and the `ValidationException` message/field mapping; add a preview test that posts a source run plus a real owned `bot_id` and asserts the preview ignores it; verify `BacktestToBotTest` preview and store cases pass.
- [x] 3.3 Switch `CanCreateBacktestBot` to `canCreate`; verify `BacktestBotResourceTest` passes for owner, guest, pending/failed, foreign, all unsupported-snapshot fixtures, and a run-column-only unregistered `strategy_key`.
- [x] 3.4 Remove `BotController::store`'s duplicate `fromRun`/merge block and use the validated values prepared by the trait, but retain the owner-scoped existence re-check before `CreateBot` (or move it inside the `CreateBot` transaction) so a run deleted during validation still returns 404. Remove the now-unused `BacktestBotPrefill` injection from `store`; verify `BacktestToBotTest` parity, dynamic-grid, sweep-derived, and exit cases pass.

## 4. Integration verification

- [x] 4.1 Run `BacktestBotPrefillTest`, `BacktestDashboardTest`, `BacktestSweepDashboardTest`, and the full PHP suite with the documented Docker environment overrides; verify all pass.
- [x] 4.2 Run PHPStan level 5 and Pint `--dirty`; verify both pass with no new findings.

## Workflow follow-up

- Implement in a dedicated git worktree, not directly on `main`.
- Request review and complete the project's review requirements before merging.
- Archive the change after verification and merge.
