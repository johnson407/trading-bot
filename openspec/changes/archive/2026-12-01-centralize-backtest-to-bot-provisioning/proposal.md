# Proposal

## Why

The rules for turning a completed backtest into a paper bot are implemented in four places: the creation page, the store request trait, the API resource, and the store controller. Each copy re-checks ownership, completion status, snapshot support, the exchange allowlist, and the symbol format, and each maps failure to a different result (404, validation error, boolean, or redirect). The copies have already drifted (the resource also checks the run's `strategy_key` column against `StrategyRegistry`; the page and store do not), so a run one surface accepts can be rejected by another. This change centralizes the shared lookup, eligibility, and derivation but deliberately preserves each surface's current mapping; the run-column mismatch is documented as deferred.

## What Changes

- Introduce one backtest-to-bot source component that resolves an owner-scoped completed run and reports whether it is eligible, with an explicit reason when it is not.
- Return the derived bot values from the same component so creation, preview, and store all use the same server-derived settings rather than re-deriving them.
- Route the creation page, `PreparesSourceBacktestBot`, `CanCreateBacktestBot`, and `BotController::store` through that component while each keeps its current error mapping:
  - creation page: 404 for ineligible or unavailable sources
  - store and preview requests: `ValidationException` field errors
  - resource: boolean eligibility
- Preserve owner-scoped lookup, completed-only eligibility, `BacktestBotPrefill::supports` checks, exchange allowlist and symbol validation, the paper-only restriction, and the user-editable name override.
- Keep request validation rules as the authoritative backstop for submitted values.
- Remove the store controller's redundant second derivation, but retain an owner-scoped existence re-check before insertion so a run deleted during validation still yields 404 instead of a foreign-key failure.
- Do not change the fixed `CreateBot` persistence path or its audit entry.
- No user-visible behavior change; this is a structural refactor only.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

None. The preserved behavior is already specified by `backtest-to-bot` (create paper bot from a completed run) and `bot-provisioning` (source-backed settings are derived server-side), so no requirement text changes; `.openspec.yaml` sets `skip_specs: true`.

## Impact

- `app/Http/Controllers/BotController.php` (`create`, `store`)
- `app/Http/Requests/Concerns/PreparesSourceBacktestBot.php`
- `app/Http/Resources/Concerns/CanCreateBacktestBot.php`
- New source/eligibility component under `app/Services/Backtest`
- `tests/Feature/BacktestToBotTest.php`, `tests/Feature/BacktestToBotUiTest.php`, `tests/Feature/BacktestBotResourceTest.php`, and `tests/Feature/BacktestBotPrefillTest.php` as the regression baseline
- No route, schema, configuration, or API changes
