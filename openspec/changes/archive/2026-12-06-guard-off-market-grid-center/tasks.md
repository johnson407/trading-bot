# Tasks

## 1. Shared scale primitive

- [x] 1.1 Add `engine/internal/gridguard` with a decimal-only `OffScale(center, market)` helper returning the ratio and whether it is off scale; verify `cd engine && go test ./internal/gridguard`.
- [x] 1.2 Add table tests for the boundaries: 9.99x is in band, 10x is off scale, the inverse 1/10 is off scale, equal prices are in band, and zero or negative market prices are not evaluated; verify the tests pass.

## 2. B1: save-time off-scale rejection

- [x] 2.1 Emit a blocking `plan.center_price_scale` error from `engine/internal/plan` when `gridguard` reports an off-scale center, and suppress `plan.center_price_band` for the same setup; verify tests assert off-scale yields exactly one error and zero advisories, and >50% but <10x yields one advisory and zero errors.
- [x] 2.2 In `StoreBotRequest` and `UpdateBotRequest`, resolve market data once when the center is newly set or changed and the cache is cold, so the plan check is not bypassed by a missing preview; verify a create with an empty cache rejects an off-scale center and a failed fetch still saves with the check skipped.
- [x] 2.3 In `UpdateBotRequest`, compare the submitted center with the stored strategy center and drop only `plan.center_price_scale` when they are unchanged; have the edit preview return the same condition as `plan.center_price_band`; verify a feature test edits a name or fee on a stored off-scale bot and succeeds, the preview shows the advisory, and a changed center is rejected.
- [x] 2.4 Update `tests/Feature/BotCreationTest.php` so the existing off-scale stale-center case expects a `center_price` rejection, keep a separate >50%/<10x case for `plan.center_price_band`, and re-anchor the "rounds to zero" case so it isolates precision; verify the focused `--filter=BotCreationTest` run passes.
- [x] 2.5 Extend `tests/Unit/EngineGridPlanTest.php` for the scale error, advisory suppression, and the missing-market-data path; verify the focused filter passes.
- [x] 2.6 Add a source-backed creation test proving an off-scale backtest snapshot center is rejected on `center_price`; verify the focused backtest-to-bot test passes.
- [x] 2.7 Update `docs/bot-parameters.md` to separate the blocking scale error, the suppressed advisory, and crossed placement; verify the documented fields and messages match the tests.

## 3. B2: runtime off-market guard and pause cause

- [x] 3.0 Add a forward-only migration replacing `bots_pause_reason_check` with the existing value list plus `grid_off_market`; verify a migration test and a direct `pause_reason = 'grid_off_market'` insert succeed. Keep `down()` a no-op because migrations are forward-only.
- [x] 3.1 Add `grid_off_market` to the pause-cause set in `engine/internal/runtime/pause.go` and extend `pause()` with an optional metadata argument for the risk event; verify `go test ./internal/runtime` writes the cause and metadata.
- [x] 3.2 Add the start/resume guard on every start path for an initialized ladder: `applyStatus`, `applyDesired`, and startup stale-tick auto-resume. Compare the active grid's current center (config fallback) with a `bots.settings.mark_price` whose `mark_price_at` is no older than the stale threshold, and pause before setting running when off scale; skip uninitialized state because the first-ladder guard handles it. Verify tests for a resume with persisted initialized state, a trailing grid recentered away from its config center, a reconciler start, a guarded auto-resume, a live bot sending no venue order, and missing or stale marks skipping the start guard.
- [x] 3.3 Add the first-ladder guard for any uninitialized state (fresh bot or reset rebuild) before state persistence, `syncGrid`, and `placeOrders`; verify tests for a fresh start with no stored mark and a reset rebuild with an old active grid: no replacement orders, the existing grid unchanged, and paused with `grid_off_market`.
- [x] 3.4 Record one `risk.grid_off_market` risk event with `center_price`, `market_price`, and `ratio`, and include the paused outcome and cause in the tick completion record; verify the activity/risk and tick-record tests.
- [x] 3.5 Confirm the stale `pause_reason = stale_tick` allowlist excludes `grid_off_market` and add a test that an off-market pause is not resumed on engine start; verify `go test ./internal/runtime`.
- [x] 3.6 Update `docs/engine.md` for the new cause, start/reset guard, shared-execution ladder wording, and the `crossed_intents` tick counter; update `docs/risk.md` for the new safety cause; verify the documented causes match `pauseCause.valid()`.

## 4. B3: crossed-intent skip

- [x] 4.1 Filter crossed intents in the shared placement path so paper and live drop a buy at or above the market and a sell at or below it, and count skips on the tick; verify runtime tests assert no order row, no fill, and the counter.
- [x] 4.2 Apply the same predicate in the replay/backtest placement loop; verify replay tests and `cd engine && go test ./... -run Parity -count=1`.
- [x] 4.3 Record one aggregated `order.crossed_level` activity per tick with the count and sample side/limit/market tuples, add the type to `ActivityRecorder::ENGINE_TYPES`, and include the count in the tick completion record; verify the activity and tick-record tests.
- [x] 4.4 Update the golden and parity fixtures that place crossed levels so they assert the skip instead of a fill; verify `cd engine && go test ./...`.
- [x] 4.5 Add a fake-venue live test proving a crossed intent sends no order but records the same warning; verify the parity or live fake-venue test.
- [x] 4.6 Add a runtime test where the market moves back and a previously skipped level is placed on a later tick; verify it passes.
- [x] 4.7 Document the crossed-intent placement rule in `docs/bot-parameters.md`; verify the documented behavior matches the runtime tests.

## 5. Integration verification

- [x] 5.1 Run the engine suite and the parity suite: `cd engine && go test ./...` and `go test ./... -run Parity -count=1`.
- [x] 5.2 Run the PHP suite with the documented testing overrides, then PHPStan and Pint; verify all three are clean, including the pause-cause migration test.
- [x] 5.3 Run `npm run build` and `npm run test:js`; verify both pass.
- [x] 5.4 Reproduce the incident end to end in a test or paper environment: an off-scale `BNB/BTC` setup is rejected at save, a pre-seeded off-scale bot pauses on start with `grid_off_market`, and a moderately off-center grid skips its crossed intents; commands and results are recorded in `verification.md`.

## Workflow follow-up

- Request code review with the repo's review process.
- Merge to `main` only after review and the verification above.
- Archive the change with the OpenSpec workflow after merge.
