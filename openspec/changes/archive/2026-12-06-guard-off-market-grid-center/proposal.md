# Proposal

## Why

A `BNB/BTC` paper bot was created with `center_price = 50000` while the pair traded at `0.009897` — about 5.05 million times the market price — and a capital allocation of `1000` whose quote asset was `BTC`. The save path accepted it because the center-price band is advisory only, so when the engine placed the ladder, six buy limits were already crossed by the market. Paper matching filled all six at market (`0.009897`), leaving six sell limits near `50,000` that can never fill, an equity of exactly `1000 BTC`, and a bogus `BTC` analytics series. The engine's arithmetic was correct; nothing rejected or defused a grid whose price scale was wrong.

The same configuration on a live bot would have turned a grid into a burst of unintended taker buys. A 10x or 100x decimal error would also pass the live balance check, so the existing live gate does not cover it. One bad setup is permanent in analytics because equity snapshots are never rewritten and archived bots are still captured.

## What Changes

- **Reject an off-scale center price before saving.** Keep the existing >50% center-price advisory, but make a center price at least 10x above or below the latest market price a blocking preflight error (`plan.center_price_scale`) that suppresses the overlapping advisory. The error names the market price, the ratio, the quote asset, and the likely cause (decimal places or wrong quote asset). Preview and creation always enforce it; update enforces it when the submitted center changes, and downgrades it for unrelated edits of a bot whose stored center is stale. When the save path has no warm preview cache, it resolves market data once for this check; if that fails, the check is skipped and the runtime guard remains authoritative.
- **Refuse to start an off-scale grid at runtime.** On start or resume with an initialized ladder, the engine compares the active grid's current center (falling back to the configured center) with a recent engine-recorded mark price before setting the bot running; a missing or stale mark skips that check. A fresh bot or a strategy reset is guarded before its first ladder placement using the tick's market price. Outside the same 10x band the engine places nothing, pauses the bot, and records a new `grid_off_market` pause cause plus a risk event. A bot that is already running with an initialized ladder when this image deploys is not re-checked; it can be stopped and started or reset to apply the guard.
- **Never submit an already-crossed limit.** Before placement, the engine drops any intent whose limit is already marketable (`buy` limit at or above the market, `sell` limit at or below the market), then records one aggregated `order.crossed_level` warning per tick with the count and sample levels, and counts the skipped intents in the tick completion record. Resting orders that later become crossed still fill as before. Skipping is shared by paper, live, and replay so parity holds.
- Update the `bot-provisioning`, `bot-runtime`, `grid-trading`, `execution-parity`, and `strategy-engine` specs, the engine plan and runtime code, the PHP create/update validation, the pause-cause constraint, and the documented errors, pause causes, and tick counters.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `bot-provisioning`: preflight gains a blocking off-scale center-price error that suppresses the advisory for the same setup; updates with an unchanged center stay editable.
- `bot-runtime`: pause provenance adds `grid_off_market` behind a forward migration, and the engine gains an off-market guard on start/resume and before a reset rebuild.
- `grid-trading`: placement skips limit intents already crossed by the market, and per-level placement and fill handling defer to that rule.
- `execution-parity`: paper, live, and replay share the crossed-intent skip rule so identical inputs produce identical placements.
- `strategy-engine`: Simple and Dynamic strategies emit order intents, whose placement is subject to the crossed-intent rule, instead of promising an order at every armed level.

## Impact

- Go: `engine/internal/gridguard` (new shared ratio rule), `engine/internal/plan` (scale error and advisory suppression), `engine/internal/runtime` (start/reset guard, pause cause, pause metadata, crossed-intent skip, tick counter), `engine/internal/execution` and `engine/internal/backtest` (shared placement behavior and replay).
- PHP: `app/Http/Requests/StoreBotRequest.php`, `UpdateBotRequest.php`, `PreviewBotRequest.php`, the shared plan request builder, `app/Domain/Activity/ActivityRecorder.php` (new engine activity type), and one forward-only migration extending `bots_pause_reason_check` with `grid_off_market`.
- Docs: `docs/bot-parameters.md`, `docs/engine.md`, and `docs/risk.md` (pause cause and tick counters).
- Tests: engine plan, gridguard, runtime start/reset guard, pause provenance/auto-resume, crossed-intent paper/live/replay and parity fixtures, pause-cause migration, and Laravel creation/update tests including source-backed creation.
- No live-trading gate, credential, balance, or confirmation behavior changes. `TRADING_LIVE_ENABLED` stays false outside the documented drill exception.
