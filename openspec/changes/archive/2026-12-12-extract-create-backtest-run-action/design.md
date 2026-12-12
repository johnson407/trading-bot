# Design

## Context

See `proposal.md` — Why. `BacktestController::store` (`app/Http/Controllers/BacktestController.php:99-166`) resolves an owner-scoped bot, authorizes the view, parses the timeframe and dates, validates the period, builds the snapshot, inserts the run, publishes `backtest.run`, and recovers from a publication failure. `CreateBacktestSweep` already owns the equivalent multi-run persistence and publication duties, so only the single-run path remains inline.

Constraints that shape the extraction:

- The controller must keep the owner-scoped lookup because it is what turns a foreign or archived bot into **403**; a nonexistent `bot_id` is rejected earlier by `StoreBacktestRequest`'s `exists:bots,id` rule.
- `StoreBacktestRequest` and the route's throttle stay at the HTTP boundary.
- Period and snapshot failures are user-correctable input errors, and their current field keys (`end_at`, `timeframe`, `bot_id`) and messages are observable.
- Publication failure is an expected outcome that leaves a `Failed` run behind; it is not an exception the request should turn into a 500.
- The sweep action's publish-failure contract is out of scope and must not change.

## Goals / Non-Goals

**Goals:**

- Put single-run backtest creation, including publication-failure recovery, in one action that can run without an HTTP request.
- Preserve the exact controller-visible behavior and the run row produced today.
- Make the action's result explicit so the controller maps two outcomes instead of inspecting run status.

**Non-Goals:**

- No change to routes, request rules, throttle, redirects, flash text, or response codes.
- No change to `CreateBacktestSweep`, its controller, or its outcome signaling.
- No shared run-attribute recorder between single-run and sweep creation.
- No transaction around the single insert; today's flow has none.
- No new logging in the publish-failure path; today's single-run flow logs nothing there.
- No `backtesting` requirement change; behavior is unchanged.

## Decisions

### 1. Action signature and collaborators

`App\Actions\CreateBacktestRun` is constructed with `BacktestSnapshotBuilder`, `BacktestPeriodValidator`, and `CommandPublisher`, matching `CreateBacktestSweep`'s use of the snapshot builder and publisher. The entry point is:

```php
public function handle(
    User $user,
    Bot $bot,
    Timeframe $timeframe,
    DateTimeImmutable $startAt,
    DateTimeImmutable $endAt,
    ?string $name = null,
): CreateBacktestRunResult
```

Parsing validated request strings into `Timeframe` and UTC `DateTimeImmutable` values stays in the controller, exactly as the sweep controller does. The action receives domain values, not a request.

Alternative considered: accept `StoreBacktestRequest`. Rejected because it makes the workflow HTTP-bound and impossible to exercise directly from a test or command.

### 2. Ownership and authorization split

The controller keeps the owner-scoped lookup, the existing authenticated-user type guard (`abort_unless($user instanceof User, 403)`, also used by `BotController::update`), and `authorize('view', $bot)`. The action re-checks `$bot->user_id !== $user->id` and throws `InvalidArgumentException`, matching `CreateBacktestSweep`. From HTTP both guards are unreachable because the lookup already scopes to the actor and the route is authenticated, so the controller adds no new exception mapping. The action guard still protects future non-HTTP callers.

Alternative considered: move authorization into the action. Rejected for this change because the policy decision and the 403 response belong to the HTTP boundary here, unlike `UpdateBot` where authorization must be rechecked under a row lock.

### 3. Validation errors stay `ValidationException`

The action calls `BacktestPeriodValidator` and throws `ValidationException::withMessages([$field => $message])` using the returned field. Snapshot construction stays wrapped in `try/catch (Throwable)` and still maps to `bot_id` with the exception message.

This matches `UpdateBot`'s use of `ValidationException` for user-correctable input and keeps the controller free of mapping code. Action-level tests assert the exception field and message.

Alternative considered: return a reason object for validation. Rejected because it would add a second result channel for cases that already have one clear representation.

### 4. Explicit outcome for publication

`App\Actions\CreateBacktestRunResult` is a final readonly object carrying the run and a `CreateBacktestRunOutcome` enum:

| Outcome | Meaning | Controller mapping |
|---|---|---|
| `Queued` | Run created and `backtest.run` published | Existing success redirect |
| `PublishFailed` | Run created, publish threw, run marked `Failed` | Existing error redirect |

On `PublishFailed` the action performs the same `forceFill` write as today: status `Failed`, error `CreateBacktestRun::PUBLISH_FAILED_MESSAGE` (`The backtest job could not be queued.`), and `finished_at = now('UTC')`. It then returns the result without throwing and without logging. The controller uses the same constant for `withErrors(['backtest' => ...])`, so the run row and the flash cannot drift apart.

Alternative considered: return the run and let the controller check `$run->status`. Rejected because the controller would re-derive recovery state, the coupling this refactor is meant to remove. The sweep action keeps its current shape; aligning it is a separate change.

### 5. Persistence stays literal

The action inserts the same `BacktestRun` attributes as the controller does today, including the copied bot fields, `config_snapshot`, `Pending` status, and `progress = 0`. Name resolution remains `(string) ($name ?: $bot->name.' backtest')`, where `$name` is the validated nullable request value.

Alternative considered: extract a shared run factory with the sweep action. Rejected because the sweep overrides strategy fields, attaches a sweep id, labels each run differently, and works inside a multi-row transaction. Sharing now would couple two workflows that only look similar at the column list.

## Risks / Trade-offs

- **The new result type is extra API surface** → Keep it to one enum and one readonly result, mirroring `BotUpdateOutcome`; it replaces status inspection rather than adding a parallel mechanism.
- **Single-run and sweep actions signal failure differently** → Explicitly out of scope, documented here, and isolated to one controller branch each. A later change can align them.
- **The ownership guard is dead code from HTTP** → Cheap defense in depth consistent with `CreateBacktestSweep`; action tests cover it.
- **Behavior drift in error ordering or field keys** → Keep the existing `BacktestDashboardTest` cases and add HTTP assertions for the publish-failure redirect/error and the success flash; action tests assert period fields, `bot_id`, the full copied run row, the command envelope, and the publish-failure row.

## Migration Plan

No migration or deployment step. The route, queue contract, and persisted shape are unchanged. Rollback is a normal revert of the refactor.
