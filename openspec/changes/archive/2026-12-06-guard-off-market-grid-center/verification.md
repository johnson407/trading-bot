# Verification — guard-off-market-grid-center

Date: 2026-12-06
Worktree: `/home/johnson/.local/share/opencode/worktree/3019d7/guard-off-market-grid`
Branch: `openspec/guard-off-market-grid-center`

## Engine

The engine module lives in `engine/`. The PostgreSQL runtime tests need the
test database and the worktree Compose network:

```bash
docker run --rm \
  -v "$PWD":/src -w /src/engine \
  -e RUNTIME_TEST_DSN='postgres://postgres:secret@postgres:5432/trading_bot_test?sslmode=disable' \
  --network guard-off-market-grid_default \
  golang:1.24 sh -c 'go test ./... -count=1'
```

Result: every package passed, including `internal/runtime` (11.260s),
`internal/plan`, `internal/gridguard`, `internal/backtest`, and
`internal/store/postgres`.

Parity:

```bash
docker run --rm \
  -v "$PWD":/src -w /src/engine \
  -e RUNTIME_TEST_DSN='postgres://postgres:secret@postgres:5432/trading_bot_test?sslmode=disable' \
  --network guard-off-market-grid_default \
  golang:1.24 sh -c 'go test ./... -run Parity -count=1'
```

Result: `internal/execution` and `internal/runtime` parity tests passed.

## PHP

Run inside the worktree `app` container with the documented overrides:

```bash
docker compose exec -u www-data \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
  -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  app composer test
```

Result: **943 passed, 1 skipped** (`CcxtTestnetTest`, opt-in), 6531 assertions.

Focused suite:

```bash
docker compose exec -u www-data \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync \
  -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  app php artisan test \
  --filter='BotUpdateTest|BotCreationTest|EngineGridPlanTest|AlertConfigTest|BotPauseProvenanceMigrationTest|BacktestToBotTest'
```

Result: **146 passed** (881 assertions).

```bash
docker compose exec -u www-data app vendor/bin/phpstan analyse --memory-limit=1G --no-progress
docker compose exec -u www-data app vendor/bin/pint \
  app/Domain/Grid/ValueObjects/GridPlan.php \
  app/Http/Requests/PreviewBotRequest.php \
  app/Http/Controllers/BotController.php \
  app/Http/Requests/UpdateBotRequest.php \
  config/alerts.php \
  tests/Feature/BotUpdateTest.php \
  tests/Feature/BotCreationTest.php \
  tests/Feature/AlertConfigTest.php \
  tests/Fixtures/engine_alert_events.php \
  tests/Unit/EngineGridPlanTest.php
```

Result: PHPStan **no errors**; Pint **10 files PASS**.

## Frontend

```bash
docker compose exec app npm run build
docker compose exec app npm run test:js
```

Result: Vite built 832 modules and emitted the manifest; **85 JS tests passed**.

## OpenSpec

```bash
openspec validate guard-off-market-grid-center --strict
```

Result: valid.

## Incident reproduction in tests

The bot 9 incident is reproduced by the following checks:

1. **Save-time rejection** — `tests/Feature/BotCreationTest.php`
   - `rejects an off-scale stale center price from another symbol` asserts
     `plan.center_price_scale` on `center_price`.
   - `resolves market data on a cold save and rejects an off-scale center`
     covers a save without a warm preview cache.
   - `surfaces a moderately stale center price from another symbol as an
     advisory` keeps the 50% band advisory below 10x.
   - `tests/Feature/BotUpdateTest.php` covers the unchanged-center exemption and
     preview advisory, and rejection of a changed off-scale center.
2. **Runtime pause on start/reconcile/auto-resume/reset** — engine runtime tests:
   - `TestStartGuardPausesOffMarketInitializedLadder`
   - `TestStartGuardStopsALiveBotBeforeAnyVenueOrder`
   - `TestStartGuardUsesTheActiveGridCenter`
   - `TestStartGuardAllowsAnUninitializedResetRebuildToStart`
   - `TestDesiredStatusStartIsGuarded`
   - `TestAutoResumeIsGuarded`
   - `TestStartGuardSkipsAStaleMark`
   - `TestStartGuardUsesTheMarkTimestampNotTheLastSuccessfulTick`
   - `TestFirstLadderGuardPausesBeforePersistingAnything`
   - `TestFirstLadderGuardPausesAResetRebuildBeforeReplacingTheGrid`
3. **Crossed-intent placement** — engine runtime and backtest tests:
   - `TestPaperPlacementSkipsCrossedIntents`
   - `TestLiveVenueSkipsCrossedIntentAndRecordsActivity`
   - `TestLivePlacementSkipsCrossedIntentsBeforeTheVenue`
   - `TestPlaceIntentsSkipsCrossedLevels`
4. **Moderately off-center grid** — the advisory test above creates a bot with
   a 5x center and no blocking error; its crossed levels are covered by the
   placement tests.
