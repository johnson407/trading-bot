# Design

## Context

See `proposal.md` for motivation. Four surfaces currently derive backtest-to-bot state:

- `BotController::create` (`app/Http/Controllers/BotController.php:88-166`): owner lookup, completed check, `BacktestBotPrefill::supports`, snapshot `bot` shape, exchange allowlist, symbol format, then `fromRun`.
- `PreparesSourceBacktestBot` (`app/Http/Requests/Concerns/PreparesSourceBacktestBot.php`): owner lookup, live-mode guard, `fromRun`, name override, preset/live clearing.
- `CanCreateBacktestBot` (`app/Http/Resources/Concerns/CanCreateBacktestBot.php`): owner, completed, run strategy registry, `supports`, snapshot `bot`, exchange allowlist, symbol format.
- `BotController::store` (`app/Http/Controllers/BotController.php:241-268`): owner lookup and `fromRun` a second time, after the request trait already prepared the same values. The lookup also re-checks existence after validation.

`BacktestBotPrefill::supports()` is already the snapshot contract: it validates strategy key consistency, registry membership, exchange/symbol shape, decimals, per-strategy requirements, and exits. The duplicated part is ownership/status plus the exchange allowlist and the endpoint-specific error mapping.

Current behavior that must not change (asserted by tests):

| Case | Create page | Preview/store request | Resource |
|---|---|---|---|
| Missing, foreign, or deleted run | 404 | 404 | `false` |
| Not completed | 404 | 422 on `source_backtest_run_id` | `false` |
| Unsupported snapshot | 404 | 422 on `source_backtest_run_id` | `false` |
| Snapshot exchange outside allowlist | 404 | request rules report `exchange` | `false` |
| Live mode with a source run | n/a | 422 on `mode` | n/a |
| Guest | n/a | n/a | `false` |

Tampered browser fields are replaced by derived values before validation; the request rules remain the backstop.

## Goals / Non-Goals

**Goals:**

- One component owns owner-scoped lookup, source eligibility, and derived values.
- Each surface maps the result with its current error semantics.
- Remove `store`'s redundant second derivation while retaining an owner-scoped existence re-check before insertion.
- Keep `BacktestBotPrefill` as the single snapshot contract.

**Non-Goals:**

- No change to `BacktestBotPrefill::supports` or `fromRun`.
- No change to `CreateBot` persistence, risk checks, or audit context.
- No change to request rules, routes, UI, or response shapes.
- No unification of user-facing error messages across surfaces.
- No change to sweep-created runs or `CreateBacktestSweep`.

## Decisions

### 1. A dedicated source component

`App\Services\Backtest\BacktestBotSource` wraps `BacktestBotPrefill`:

```php
public function find(User $user, int $runId): BacktestRun;
public function evaluate(
    BacktestRun $run,
    ?User $user,
    bool $withValues = true,
): BacktestBotSourceResult;
public function canCreate(BacktestRun $run, ?User $user): bool;
```

- `find` performs the owner-scoped lookup and throws `ModelNotFoundException`, preserving the current 404 for missing, foreign, and deleted runs.
- `evaluate` checks guest, ownership, completed status, and `supports`, computes the exchange allowlist separately into `exchangeAllowed`, and returns the derived values when usable and `$withValues` is true. With `$withValues: false` it returns `values: null`. `usable` must not fold in `exchangeAllowed`, because the request trait needs derived values so the existing `exchange` rule can report the field error.
- `canCreate` returns true only when `evaluate($run, $user, withValues: false)` is usable, its `exchangeAllowed` flag is true, and the run-column `strategy_key` is registered (Decision 4), matching the resource's boolean. The page and request trait use `evaluate` directly so they do not inherit this stricter check.
- The resource can serialize up to `sweep_max_runs` (24) rows, so `canCreate` must not pay for `fromRun` derivation on every row.

Alternative considered: put ownership in `BacktestBotPrefill`. Rejected because prefill is a snapshot/conversion service and should not query users or runs.

### 2. Typed result instead of exceptions for eligibility

`App\Services\Backtest\BacktestBotSourceResult` is a final readonly object with:

- `usable` (bool)
- `reason` (`BacktestBotSourceReason` enum: `Guest`, `NotOwner`, `NotCompleted`, `UnsupportedSnapshot`, `None`)
- `values` (`?array`, from `fromRun` when usable and values were requested)
- `exchangeAllowed` (bool)

Expected ineligibility is data, not an exception. This lets the page return 404, the request trait throw `ValidationException`, and the resource return `false` without catching domain exceptions. `ModelNotFoundException` remains an exception because it maps uniformly to 404.

### 3. Per-surface mapping stays local

- **Creation page:** `find`; `evaluate`; `abort(404)` unless `usable && exchangeAllowed`; render `sourceRun` from the run and `initial` from `values`.
- **`PreparesSourceBacktestBot`:** `find`; if `mode === 'live'`, throw the existing `mode` validation error (the live guard stays after `find` and before eligibility, exactly as today); `evaluate`; if not usable, throw `ValidationException` on `source_backtest_run_id` with `NotCompleted` → "Only completed backtests can create a bot." and `UnsupportedSnapshot` → "The backtest snapshot cannot be used to create a bot." (the current `InvalidArgumentException` messages); merge `values`; when `$preview`, set `bot_id` to `null` exactly as today; apply the non-empty name override; clear `preset_key`/`live_confirmation`; return `true` so both callers keep their early return. Ignore `exchangeAllowed` so the existing `exchange` rule reports the field error.
- **`CanCreateBacktestBot`:** return `canCreate`.
- **`BotController::store`:** delete the `fromRun`/merge block and use `$request->validated()`, which already contains the values merged by the trait before validation. Keep the owner-scoped existence re-check immediately before `CreateBot`:

  ```php
  if (($data['source_backtest_run_id'] ?? null) !== null) {
      BacktestRun::query()
          ->where('user_id', $request->user()->id)
          ->findOrFail((int) $data['source_backtest_run_id']);
  }
  ```

  The second lookup is not purely redundant: a run deleted during the request's grid-plan validation would otherwise reach the foreign-key insert and surface as a 500 instead of the current 404. The snapshot is immutable (`BacktestRun::booted()`), so re-deriving is unnecessary, but re-checking existence is not. The validated-name behavior is unchanged because the trait only overrides the name when the user supplied one.

Alternative considered: have every surface throw the same exception. Rejected because the tests assert different statuses and field errors per surface.

### 4. Keep the resource's run-column strategy check

`CanCreateBacktestBot` also checks `$run->strategy_key` against `StrategyRegistry`, while `fromRun` uses the snapshot key. Keep that as a resource-level complement inside `canCreate` so the refactor does not widen stricter behavior to the page and store. A future snapshot/column consistency rule can be proposed separately.

### 5. Request rules remain authoritative

`StoreBotRequest` and `PreviewBotRequest` continue to validate the merged values (exchange allowlist, strategy key, symbol, decimals, strategy requirements, grid plan). The source component only decides whether a run can be used at all; it does not replace field validation.

## Risks / Trade-offs

- **Accidental behavior change in one surface** → Encode the mapping table above as tests before switching call sites; run `BacktestToBotTest`, `BacktestToBotUiTest`, `BacktestBotResourceTest`, `BacktestDashboardTest`, and `BacktestSweepDashboardTest`.
- **Dropping a derived field in `store`** → `store` will rely on the trait's merged values. Every key returned by `fromRun` is present in `StoreBotRequest` rules; verify with the existing preview/store parity test and the dynamic-grid, martingale, and trailing fixtures.
- **Deletion race in `store`** → Keep the owner-scoped existence re-check before insertion; otherwise a run deleted during validation changes the current 404 into a foreign-key failure/500.
- **Preview evaluating the wrong bot** → Keep the preview-only `bot_id = null` clearing. A tampered, owned `bot_id` must not supply strategy, exchange, symbol, inventory, or limits to a source-backed preview. Add a preview test with a real owned `bot_id`.
- **Hidden extra query in the evaluator** → `evaluate` takes a loaded `BacktestRun`; only `find` queries. `canCreate` must pass `withValues: false` so the resource does not derive values for every row.
- **Error-message drift for unsupported snapshots** → Keep the current `InvalidArgumentException` texts verbatim and assert them on the trait surface; do not change status codes or field names.
- **Name override divergence** → Keep the trait's "user name wins when non-empty" rule and the page's derived name; do not unify them.

## Migration Plan

No data or schema changes. Switch the four call sites in one commit so no surface uses an intermediate rule set. Revert restores the duplicated checks; no engine or persistence state is involved.

## Verification

```bash
for filter in BacktestToBotTest BacktestToBotUiTest BacktestBotResourceTest \
  BacktestBotPrefillTest BacktestDashboardTest BacktestSweepDashboardTest; do
  docker compose exec -u www-data \
    -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
    -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
    -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
    app php artisan test --filter="$filter"
done
```

- Full PHP suite, PHPStan level 5, Pint.
