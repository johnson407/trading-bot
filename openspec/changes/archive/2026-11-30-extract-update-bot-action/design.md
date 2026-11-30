# Design

## Context

See `proposal.md` for motivation. The current workflow lives in `BotController::update` (`app/Http/Controllers/BotController.php:491-660`) and depends on `UpdateBotRequest` for field rules, grid-plan validation, and an initial authorization check. Most other bot mutations follow the action pattern: `CreateBot`, `StartBot`, `PauseBot`, `StopBot`, and `CancelBotOrder` own their workflow and the controller maps exceptions to responses. Archive/restore (`destroy`/`restore`) remain inline and are out of scope.

Two constraints shape the extraction:

- **Presence semantics.** `update` uses `$request->has('fee_rate')` and `$request->has('tick_interval_seconds')`, not `filled()`. An explicit `fee_rate: null` currently becomes `'0'` and is written, while an absent fee keeps the current value. Passing only `validated()` into the action would lose that distinction.
- **Expected outcomes are not exceptions.** No-op, reconcile, strategy reset, and publication failure are normal results. Only validation, authorization, and missing-row cases should throw.

`PreviewBotRequest::proposedEdit()` already rebuilds the same proposed array with slightly different fallbacks (`filled()` for fee, `has()` for interval). The shared part is the array shape; the fallback rules must stay with each caller.

## Goals / Non-Goals

**Goals:**

- Put the entire update workflow in one action that can be called without an HTTP request or response.
- Preserve every current behavior: lock, authorization recheck, running-paper confirmation, diff, writes, pending flags, audit, publication, and failure recovery.
- Make the action's result explicit so the controller maps outcomes instead of re-deriving flags.
- Remove the duplicated proposed-edit projection.

**Non-Goals:**

- No changes to routes, request rules, response codes, flash text, or audit payloads.
- No change to `bot-runtime` requirements; the reconcile behavior is already specified.
- No extraction of `destroy`/archive or a controller/namespace split.
- No fix for the running-paper + `strategy_reset_pending` edge case; this change preserves it and adds a characterization test.
- No change to the `bot.config` payload or publication ordering.

## Decisions

### 1. Action signature and collaborators

`App\Actions\UpdateBot` is constructed with `ActivityRecorder` and `CommandPublisher`, matching `StartBot`. The entry point is:

```php
public function handle(Bot $bot, User $actor, BotUpdateInput $input): BotUpdateOutcome
```

The controller keeps its early `$this->authorize('update', $bot)` and the action rechecks authorization against the locked row. The recheck stays in the action because it is part of the workflow and must happen under the lock.

Alternative considered: return the refreshed `Bot` plus flags. Rejected because callers would again interpret flags, which is the coupling being removed.

### 2. Presence-aware input object

`App\Actions\BotUpdateInput` is a final readonly object carrying:

- `name`, `capitalAllocation`, `configuration`, `confirmRunningEdit`
- `feeRate` (`?string`) and `feeRateProvided` (`bool`)
- `tickIntervalSeconds` (`?int`) and `tickIntervalProvided` (`bool`)

The controller builds it from validated input and the request's presence checks:

```php
new BotUpdateInput(
    name: (string) $request->validated('name'),
    capitalAllocation: (string) $request->validated('capital_allocation'),
    configuration: $request->strategyConfiguration($bot),
    confirmRunningEdit: $request->boolean('confirm_running_edit'),
    feeRate: $request->has('fee_rate')
        ? ($request->validated('fee_rate') === null ? null : (string) $request->validated('fee_rate'))
        : null,
    feeRateProvided: $request->has('fee_rate'),
    tickIntervalSeconds: $request->has('tick_interval_seconds')
        ? (int) $request->validated('tick_interval_seconds')
        : null,
    tickIntervalProvided: $request->has('tick_interval_seconds'),
);
```

The action maps `feeRateProvided && feeRate === null` to `'0'` and otherwise resolves current-value fallbacks from the locked row. The boundary must not `(string)`-cast an explicit null, because that would produce `''` and differ from the current `'0'` write. This keeps the HTTP-specific `has()` decision at the boundary while leaving the resolution rules in one place.

Alternative considered: accept the raw `UpdateBotRequest`. Rejected because it makes the action HTTP-bound and hard to call from tests or commands.

### 3. Shared proposed-edit projection

`App\Domain\Bot\BotUpdateProposal` exposes one builder:

```php
public static function build(
    string $name,
    string $capitalAllocation,
    string $feeRate,
    int $tickIntervalSeconds,
    array $configuration,
): array
```

It trims the name and returns the five-key array `BotEditDiff` expects. `BotUpdateInput` and `PreviewBotRequest::proposedEdit()` both resolve their own fallbacks and then call it. This shares the shape without forcing preview and update to share presence semantics.

### 4. Transaction and outcome

The action runs the same transaction body as today: lock, authorize, confirmation recheck, build proposal, load strategy config, diff and full-configuration compare, no-op return, writes, pending flags, audit. After the transaction it publishes `bot.config` when needed.

`App\Actions\BotUpdateOutcome` is an enum:

| Outcome | Meaning | Controller mapping |
|---|---|---|
| `Noop` | No diff and no pending work | `status`: "No changes." |
| `Updated` | Any non-noop edit that publishes no config command: writes, audit only, or an already-pending flag with an empty diff (the running-paper + `strategy_reset_pending` edge) | `status`: "Bot updated." |
| `Reconcile` | Reconcile published | `status`: "Bot updated. Open orders will be cancelled and the ladder rebuilt." |
| `StrategyReset` | Config reset published | `status`: "Bot updated." |
| `ReconcilePublishFailed` | Reconcile marked, publish failed | `errors.engine`: current reconcile retry message |
| `StrategyResetPublishFailed` | Reset pending, publish failed | `errors.engine`: current reset retry message |

Publication failure handling stays in the action because it mutates pending state (`strategy_reset_pending`) and decides whether the failure is recoverable. The action logs the same warning contexts and does not throw for publication failure.

Alternative considered: keep publication in the controller. Rejected because the action would return a partial result and the controller would own recovery rules again.

### 5. Preserved pending-flag matrix

The action keeps the current decisions exactly:

- Running paper: mark `reconcile_pending` when the strategy is structural, capital changed, or a reconcile is already pending; return `Reconcile`.
- Not running: mark `strategy_reset_pending` when structural; return `StrategyReset` when structural or already pending.
- No-op only when the diff is empty and neither pending flag is set.
- Audit when the diff is non-empty or a reconcile/reset is requested.

The known edge — a running paper bot with only `strategy_reset_pending` set and no diff produces no publish — is preserved as-is and returns `Updated` with no audit and no publish. The engine's periodic candidate pass (`engine/internal/runtime/runtime.go:758`) clears the flag. A characterization test records the current result so a future fix is a separate, deliberate behavior change.

### 6. Preview alignment is structural only

The preview endpoint keeps its `filled()`/`has()` fallbacks and its `bot_id` requirement. It only shares `BotUpdateProposal::build`, so preview results do not change.

## Risks / Trade-offs

- **Presence regression** → Add tests for an explicit `fee_rate: null` and for an omitted interval before moving the code. Set the fixture's `tick_interval_seconds` to a non-default value (e.g. 45), because the factory default equals `config('trading.tick.interval_seconds')`; otherwise a config-default fallback would pass the omitted-interval test.
- **Authorization timing changes** → Keep the controller's initial authorize and the action's under-lock recheck. `BotEditAuthorizationTest` only exercises the policy, so add a `BotUpdateTest` case that binds a stale idle model, sets the row to `running`/`live`, PATCHes, and asserts 403 with the name unchanged.
- **Publication outcome drift** → Use the enum table as the contract and assert every branch with feature tests; keep the existing flash strings unchanged.
- **Pending-flag matrix regression** → Move the block verbatim, then run `BotUpdateTest` and the direct `UpdateBotActionTest`; confirm the publish-failure cases leave `reconcile_pending` / `strategy_reset_pending` set. `BotReconcilePendingTest` only asserts the model cast and factory state, not update behavior.
- **Larger review surface** → Implement in a worktree, keep the extraction mechanical, and avoid opportunistic cleanups.
- **Preview/update divergence** → Share only the array builder; do not unify fallback semantics.

## Migration Plan

No data or schema changes. Implement behind the existing route with no feature flag. If a regression appears, revert the commit; the controller method is restored and the engine sees the same commands and pending flags.

## Verification

```bash
docker compose exec -u www-data \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
  -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  app php artisan test --filter=UpdateBotActionTest

docker compose exec -u www-data \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
  -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  app php artisan test --filter=BotUpdateTest

docker compose exec -u www-data \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
  -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  app php artisan test --filter=BotEditAuthorizationTest
```

- Preview tests that cover `proposedEdit` (`BotPreviewTest`), with `BotEditPageTest` as a no-regression check only.
- Full PHP suite, PHPStan level 5, Pint.
