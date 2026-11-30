# Proposal

## Why

`BotController::update` owns roughly 170 lines of mixed concerns: HTTP authorization and redirect mapping sit alongside the row lock, running-paper confirmation recheck, configuration diff, persistence, pending-flag bookkeeping, audit recording, and `bot.config` publication. Every bot mutation except archive/restore already delegates to a single action, so update is the outlier and cannot be exercised without an HTTP request or response.

The same five-key proposed-edit array shape is also rebuilt inside `PreviewBotRequest::proposedEdit`. The fallback rules intentionally differ today: preview uses `filled('fee_rate')`, while update uses `has('fee_rate')`, so an explicit `fee_rate: null` previews as unchanged while update stores `0`. Sharing only the shape removes the duplication without silently changing that behavior.

## What Changes

- Add an `UpdateBot` action that accepts the actor and a presence-aware update input, and returns an explicit outcome describing the edit.
- Move into the action: row lock, authorization recheck under the lock, running-paper confirmation recheck, diff and full-configuration comparison, bot and strategy-config writes, pending-flag decisions, audit entry, and post-commit `bot.config` publication.
- Keep publication failure handling inside the action: preserve `reconcile_pending` / `strategy_reset_pending` for engine retry and report the failure as an outcome instead of an exception.
- Share the five-key proposed-edit array shape between `PreviewBotRequest` and the update path, while each caller keeps its own fallback rules (`filled()` for preview, `has()` for update).
- Reduce `BotController::update` to authorization plus mapping the action outcome to the existing redirects and flash messages.
- Preserve routes, request validation, confirmation semantics, decimal-string handling, no-op behavior, and audit payloads.
- No user-visible behavior change; this is a structural refactor only.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. The preserved behavior is already specified by `bot-runtime` "Running paper configuration reconcile" / "Pending reconcile recovery" and `trading-dashboard` "Bot editing", so no requirement text changes.

## Impact

- `app/Http/Controllers/BotController.php` (`update` becomes a thin mapper)
- New `app/Actions/UpdateBot.php`, `app/Actions/BotUpdateInput.php`, `app/Actions/BotUpdateOutcome.php`, and `app/Domain/Bot/BotUpdateProposal.php`
- `app/Http/Requests/PreviewBotRequest.php` (reuse the shared proposed-edit array shape)
- `tests/Feature/BotUpdateTest.php` and the new `tests/Feature/UpdateBotActionTest.php`, plus preview tests, as the regression baseline
- No route, schema, configuration, or API changes
