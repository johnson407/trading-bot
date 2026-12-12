# Proposal

## Why

`BacktestController::store` still mixes HTTP concerns with a workflow that spans owner-scoped lookup, period validation, snapshot construction, persistence, engine publication, and publish-failure recovery. Every other backtest creation path already delegates persistence and publication to an action, so single-run submission is the remaining outlier and cannot be exercised without an HTTP request. This is the last open item from #56.

## What Changes

- Add a `CreateBacktestRun` action that accepts the actor, the owned bot, a timeframe, UTC start/end, and an optional name.
- Move into the action: the ownership re-check, period validation, snapshot construction and its error mapping, `BacktestRun` persistence, `backtest.run` publication, and publish-failure recovery.
- Return an explicit result carrying the created run and a `Queued` or `PublishFailed` outcome so the controller maps feedback instead of inspecting run state.
- Reduce `BacktestController::store` to the owner-scoped lookup, the existing authenticated-user guard and view authorization, timeframe/date parsing, and the two existing redirects.
- Preserve every externally visible behavior: 403 for a bot that exists but is not in the actor's active bot set (foreign or archived), nonexistent IDs rejected earlier by the request's `exists:bots,id` rule, field-specific validation errors, the snapshot error landing on `bot_id`, the run's starting state and copied fields, the publish-failure error text, redirect targets, flash messages, throttling, and decimal strings.
- No user-visible behavior change and no requirement change; this is a structural refactor only.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. The behavior is already specified by the `backtesting` capability, and this change only relocates its implementation.

## Impact

- `app/Http/Controllers/BacktestController.php` (`store` becomes a thin mapper)
- New `app/Actions/CreateBacktestRun.php`, `app/Actions/CreateBacktestRunResult.php`, and `app/Actions/CreateBacktestRunOutcome.php`
- New `tests/Feature/CreateBacktestRunActionTest.php`
- Existing `tests/Feature/BacktestDashboardTest.php` keeps its current cases as the HTTP baseline and gains publish-failure and flash assertions
- No route, schema, configuration, queue, or API changes
