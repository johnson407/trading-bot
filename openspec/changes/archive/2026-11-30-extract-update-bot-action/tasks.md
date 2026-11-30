# Tasks

## 1. Pin current behavior

- [x] 1.1 In `BotUpdateTest`, set the bot's `tick_interval_seconds` to 45 (not the factory/config default), then PATCH its current values with `'fee_rate' => null` and no `tick_interval_seconds` key. Assert `fee_rate === '0.00000000'`, `tick_interval_seconds === 45`, and the `bot.updated` diff contains only `fee_rate`. Confirm the test fails if the action falls back to the config interval instead of the stored value.
- [x] 1.2 Add a characterization test for a running paper bot that has only `strategy_reset_pending` set and submits an unchanged edit, documenting the current "updated with no publish" result; verify the test passes before any extraction.
- [x] 1.3 Add a `BotUpdateTest` case that binds a stale idle model, sets the row to `running`/`live`, PATCHes, and asserts 403 with the name unchanged; verify it passes against the current under-lock authorization recheck.

## 2. Shared proposal projection

- [x] 2.1 Add `App\Domain\Bot\BotUpdateProposal::build()` returning the five-key proposed array, with a unit test covering name trimming and decimal-string passthrough; verify the new test passes.
- [x] 2.2 Switch `PreviewBotRequest::proposedEdit()` to use `BotUpdateProposal::build()` while keeping its `filled()`/`has()` fallbacks; verify `BotPreviewTest` passes unchanged and `BotEditPageTest` remains green as a no-regression check.

## 3. UpdateBot action

- [x] 3.1 Add `App\Actions\BotUpdateInput` with presence booleans for fee rate and tick interval plus the actor-facing fields; verify PHPStan accepts it and the input is exercised by the action tests in 3.2.
- [x] 3.2 Implement `App\Actions\UpdateBot::handle()` with the locked transaction body, writes, pending-flag matrix, and audit entry moved verbatim. Add `tests/Feature/UpdateBotActionTest.php` that calls `app(UpdateBot::class)->handle($bot, $user, $input)` with no HTTP request and covers no-op, name-only, and structural edits. `BotUpdateTest` still exercises the old controller until 3.4 and cannot verify this task.
- [x] 3.3 Add `BotUpdateOutcome` and post-transaction `bot.config` publication with the existing log contexts and pending-flag recovery; verify `UpdateBotActionTest` asserts `Reconcile`, `StrategyReset`, `ReconcilePublishFailed` (with `reconcile_pending` still true), and `StrategyResetPublishFailed` (with `strategy_reset_pending` still true). Keep the flash-message mapping checks in `BotUpdateTest` under 3.4.
- [x] 3.4 Replace `BotController::update` with input construction and outcome-to-redirect mapping, keeping the initial authorize and all flash strings; verify `BotUpdateTest` (including the new under-lock authorization case) and `BotEditAuthorizationTest` pass.
- [x] 3.5 Confirm the publish-failure cases in `BotUpdateTest` leave `reconcile_pending` / `strategy_reset_pending` set. `BotReconcilePendingTest` only asserts the model cast and factory state.

## 4. Integration verification

- [x] 4.1 Run the full PHP suite with the documented Docker environment overrides; verify it passes.
- [x] 4.2 Run PHPStan level 5 and Pint `--dirty`; verify both pass with no new findings.

## Workflow follow-up

- Implement in a dedicated git worktree, not directly on `main`.
- Request review and complete the project's review requirements before merging.
- Archive the change after verification and merge.
