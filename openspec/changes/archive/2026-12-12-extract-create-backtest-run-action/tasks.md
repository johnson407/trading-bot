# Tasks

Run every PHP test and static-analysis command through the documented Docker wrapper from `AGENTS.md`, including the `-e APP_ENV=testing -e DB_DATABASE=trading_bot_test -e CACHE_STORE=array -e QUEUE_CONNECTION=sync -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync` overrides. The `--filter` commands below are shown in short form.

## 1. Action and result

- [x] 1.1 Add `App\Actions\CreateBacktestRunOutcome` (`Queued`, `PublishFailed`), the readonly `App\Actions\CreateBacktestRunResult`, and `App\Actions\CreateBacktestRun` with the `PUBLISH_FAILED_MESSAGE` constant, ownership re-check, period validation, snapshot error mapping, the unchanged `BacktestRun` insert, `backtest.run` publication, and fail-on-publish recovery; verify the queued-run smoke case in `tests/Feature/CreateBacktestRunActionTest.php` passes with `--filter=CreateBacktestRunActionTest`.
- [x] 1.2 Expand `tests/Feature/CreateBacktestRunActionTest.php` to the full matrix: assert `Queued` and the persisted row's `user_id`, `bot_id`, `exchange`, `symbol`, `strategy_key`, `timeframe`, `start_at`, `end_at`, `capital_allocation` (decimal string), `fee_rate` including the `'0'` fallback, `config_snapshot`, `status = Pending`, and `progress = 0`; assert the `backtest.run` envelope (`type`, `user_id`, `bot_id`, `payload['backtest_run_id']`); assert explicit, null/empty, and whitespace-only names (whitespace is preserved, unlike the sweep); assert a foreign bot throws `InvalidArgumentException`; assert period errors use `end_at` / `timeframe` and snapshot errors use `bot_id` with the exact builder messages and produce no run or command; assert publish failure returns `PublishFailed`, stores `Failed` with the exact constant message and a non-null `finished_at`, and logs no error; verify with `--filter=CreateBacktestRunActionTest`.

## 2. Controller wiring

- [x] 2.1 Reduce `BacktestController::store` to the owner-scoped lookup, `authorize('view', $bot)`, timeframe/UTC parsing, the `CreateBacktestRun` call, and the two existing redirect branches using `PUBLISH_FAILED_MESSAGE`; verify `--filter=BacktestDashboardTest` and `--filter=BotArchiveTest` pass with their existing expectations.
- [x] 2.2 Add HTTP regression cases to `tests/Feature/BacktestDashboardTest.php`: assert the success flash `Backtest queued. Results will appear as the replay progresses.`, and with `app(CommandPublisher::class)->fail = true` assert the redirect to `backtests.show`, `assertSessionHasErrors(['backtest' => 'The backtest job could not be queued.'])`, and a persisted `Failed` run with that error and a non-null `finished_at`; verify with `--filter=BacktestDashboardTest`.
- [x] 2.3 Remove controller imports and method-injected dependencies (`BacktestSnapshotBuilder`, `BacktestPeriodValidator`, `CommandPublisher`) that are no longer used; verify `phpstan analyse` reports no new errors and `pint --dirty` leaves no changes.

## 3. Integration verification

- [x] 3.1 Run the full PHP suite through the documented wrapper and confirm the previously passing count with no new failures.
- [x] 3.2 Run PHPStan level 5 and Pint over the changed files; verify both pass.
- [x] 3.3 Run `openspec validate extract-create-backtest-run-action --strict` and verify the change is valid with the specs phase skipped.

## Workflow follow-up

- Commit the refactor and open a pull request referencing #56.
- Review the diff for behavior drift before merging.
- Archive the change after review and verification, then close #56 if no other follow-up remains.
