# Go engine contract

This document is the operator-facing contract for the hybrid Laravel + Go
engine described in
`openspec/changes/adopt-hybrid-go-engine/design.md`. It covers the v1 Redis
Stream protocol, command/event types, delivery and ordering rules, status
ownership, and the heartbeat.

> **Current phase:** the Go engine under `engine/` implements the contract,
> consumer, idempotency, heartbeat, public market data, `/healthz` readiness,
> the tick loop, grid and paper-fill runtime, strategies, risk/exit guards,
> deterministic backtest replay with PostgreSQL persistence, and gated live
> placement/cancellation/reconciliation. Laravel publishes user commands and
> backtest commands, writes only `desired_status`, shows an expired heartbeat
> as a warning, and retains the emergency `CancelBotOrders` path. Live execution
> is off unless `TRADING_LIVE_ENABLED=true`; the first rollout target is Binance
> testnet, and production real-money live use needs an explicit operator yes.

## Streams

Redis Streams carry commands and results. Redis and Postgres are shared by both
processes; the stream entries are JSON envelopes stored in the field
`envelope`.

| Stream | Writer | Consumer group | Purpose |
| --- | --- | --- | --- |
| `engine.commands` | Laravel | `engine` | Start, pause, stop, cancel, kill-switch, and backtest commands |
| `engine.events` | Go engine | `laravel` | Status, failure, kill-switch, and backtest events |
| `engine.commands.dlq` | Go engine | operators | Poison commands after five failed attempts |
| `engine.events.dlq` | Laravel event consumer | operators | Poison events after five failed attempts |

v1 runs **one** engine instance. A second instance must not take over the
command group without a lock; that is a later change. A single consumer applies
entries in stream order, so commands that share an ordering key (see below)
cannot overtake each other.

## Envelope

```json
{
  "v": 1,
  "id": "01jcexxxxxxxxxxxxxxxxxxxxx",
  "type": "bot.start",
  "ts": "2026-11-23T05:00:00Z",
  "user_id": 1,
  "bot_id": 208,
  "payload": {}
}
```

- `v` is the integer schema version. This build processes `v = 1`.
- `id` is the producer-generated idempotency key (ULID or UUID). It must be
  unique per logical command.
- `ts` is UTC RFC 3339.
- `user_id` and `bot_id` are envelope fields. The engine also accepts them from
  `payload` when the envelope omits them. Bot commands must carry `user_id` so
  a user's `kill_switch` can be serialized against them.
- Unknown fields in a v1 envelope or payload are ignored.
- Payloads must never contain credentials, `APP_KEY`, raw authorization
  headers, or decrypted secrets.

Producers write the JSON to a stream field named `envelope`. The engine also
accepts `data` or `payload` as a compatibility fallback, but new producers
should use `envelope`.

The consumer decodes and normalizes the envelope once. If `bot_id` or `user_id`
is present only inside the payload, the decoded envelope copies it into the
top-level field before validation and command handling, so a payload-only id
validates and executes against the same bot. New producers should send both ids
at the top level.

### Version handling and idempotency

- A higher `v` is decoded but **not executed**. The engine logs it without
  payload/secrets, writes an `engine.command_failed` event with reason
  `unsupported_version`, records the id, and acknowledges the entry. Operators
  must upgrade the engine before publishing that version.
- A duplicate `id` is acknowledged with **no second effect**. The engine stores
  `engine:cmd:{id}` in Redis after durable effects (or a definitive rejection)
  with a TTL of at least seven days.
- A decoded v1 command whose required identifiers are missing is a definitive
  rejection (`invalid_command`): it is acknowledged with a failed event and no
  execution.
- An envelope that cannot be decoded (malformed JSON) is poison. It is retried
  like any transient failure and dead-lettered after five attempts.
- A transient processing failure is retried. After five failed attempts the
  entry is dead-lettered.

## Command types (v1)

| `type` | Required identifiers | Effect |
| --- | --- | --- |
| `bot.start` | `bot_id`, `user_id` | If startable, set runtime running and begin ticks; a live start also enforces the live gate and balance. |
| `bot.pause` | `bot_id`, `user_id` | Stop new placements; leave open orders and strategy state. |
| `bot.stop` | `bot_id`, `user_id` | Cancel open orders; mark stopped. |
| `order.cancel` | `bot_id`, `user_id`, `payload.order_id` | Cancel one order and disarm its grid level until the grid is rebuilt, paper-reconciled, or reset. |
| `kill_switch` | `user_id` | Pause every bot for the user and cancel their open orders immediately. |
| `backtest.run` | `payload.backtest_run_id` | Execute a queued backtest run. |
| `backtest.sweep` | `payload.backtest_sweep_id` | Execute a queued sweep. |

## Event types (v1)

`engine.heartbeat`, `bot.started`, `bot.paused`, `bot.stopped`,
`bot.tick_completed`, `bot.error`, `kill_switch.completed`,
`backtest.progress`, `backtest.completed`, `backtest.failed`.

The backtest event names are part of the v1 contract but this build does not
publish them; backtest results are read from Postgres. Event emission remains a
later follow-up.

The list is non-exhaustive. This build also emits `engine.command_failed` for
definitive contract rejections and dead-letters; its payload carries
`correlation_id` (the command `id`), `command_id`, `command_type`, `reason`, and
`attempts`, and never an error string or payload contents. Events that complete
a command set `correlation_id` to the command `id`.

## Delivery: at-least-once, ACK, PEL, dead-letter

1. The engine reads `engine.commands` with the `engine` consumer group, and
   `engine.backtests` with the `engine-backtests` group. Backtests use a
   separate stream so a replay cannot delay bot, order, or kill-switch
   commands.
2. It applies the command's durable Postgres effects, writes
   `engine:cmd:{id}`, and only then sends `XACK`. A failed effect or a failed
   idempotency write leaves the entry pending and is retried.
3. On engine start it auto-claims pending entries (PEL) idle for at least
   **30 seconds** and reprocesses them. If `engine:cmd:{id}` is already present,
   the entry is acknowledged with no second effect; otherwise it is retried.
4. After **five failed attempts** the command is written to
   `engine.commands.dlq` (or `engine.backtests.dlq`), an
   `engine.command_failed` event is written without secrets, the id is recorded,
   and the original entry is `XACK`ed so the group is not blocked. Operators can
   inspect or replay the dead-letter stream manually.
5. Laravel event consumers follow the same ACK, PEL auto-claim, and dead-letter
   rules on `engine.events` / `engine.events.dlq`.

### Ordering

Commands are applied in stream order. Commands that share an ordering key are
therefore serial:
- bot commands and `kill_switch` use the envelope `user_id` key when present,
  so a user's kill-switch is serialized against that user's bot commands;
- a command without `user_id` falls back to its `bot_id`.

A later command for the same bot cannot run before an earlier one. v1 consumes
each stream with a single worker, so different users also wait for each other;
the ordering key above is the contract a later concurrent executor must honour.
That optimization can run different keys in parallel without changing this
serialization rule.

## Kill-switch immediacy

Laravel performs one user action when the operator activates the kill-switch:

1. writes `desired_status = paused` for the user's bots;
2. attempts `XADD` of `kill_switch` to `engine.commands`.

When the heartbeat is fresh and `XADD` succeeds, the engine reads the command
as soon as it is available and cancels open orders without waiting for the next
tick. Independently, the engine refreshes `desired_status` from Postgres at
least every second and whenever it would place or cancel, so a paused or
stopped desired row is honoured even if the Stream is down.

**Emergency path (user-triggered only):** if Redis `XADD` fails, or the engine
heartbeat is already missing or expired, Laravel **shall**, in that same action,
cancel open orders on the user's **live** bots via `CancelBotOrders` /
`CancelOrder`. This path is not used when the heartbeat is fresh and `XADD`
succeeds. Laravel still does not write `status` or `last_error`. For paper bots,
writing `desired_status` is enough while the engine is down. Stop of a live bot
uses the same emergency cancel under the same conditions. `CancelBotOrders` is
retained for that emergency path.

The Laravel side of this wiring is implemented: start, pause, stop, and the
kill-switch write `desired_status` and publish their command; single-order
cancel publishes `order.cancel` without changing `desired_status`. The Go engine
executes those commands, including live placement when the gate is open. Stop and
kill-switch use the emergency local cancel only when the heartbeat is unavailable
or the publish fails. Single-order cancellation for paper and live bots goes
through `order.cancel`; Laravel's local exchange path is only the
kill-switch/stop emergency. The engine marks an operator-canceled level so later
ticks do not replace it. A closed live gate pauses the bot and records a risk
event; it never converts the bot to paper.

## Heartbeat

The engine `SET`s `engine:heartbeat` with TTL **10 seconds** and refreshes it at
least every **5 seconds**:

```json
{
  "ts": "2026-11-23T05:00:00Z",
  "revision": 42,
  "running_bots": 3,
  "started_at": "2026-11-23T04:55:00Z",
  "live_trading": false,
  "market_data": {
    "configured": true,
    "mode": "websocket",
    "degraded": false,
    "reason": "",
    "symbols": 2,
    "last_message_at": "2026-11-23T04:59:59Z"
  }
}
```

- `ts` is UTC RFC 3339.
- `revision` increases on each write by that process.
- `running_bots` is the number of running bots.
- `started_at` is the engine process start time in UTC RFC 3339. The dashboard
  uses it to honour the engine restart grace when deciding whether a running bot
  is stale.
- `live_trading` is the engine's authoritative `TRADING_LIVE_ENABLED` value.
- `market_data` reports whether public feed endpoints are configured
  (`configured`), the feed mode (`idle`, `websocket`, or `rest`), whether the
  feed is `degraded`, a short non-secret `reason`, the number of subscribed
  `symbols`, and the optional `last_message_at` time.
- `live_trading`, `configured`, and `degraded` are always serialized, including
  when `false`; only `last_message_at` is omitted when there has been no message.
- No credentials or secrets are included.

Laravel health and the dashboard treat a missing or expired key as **engine
unavailable** and show a warning. An expired heartbeat is a **warning only**:
it must **not** automatically pause bots, cancel orders, or activate the
kill-switch. While the engine is down, live-order cancels happen only when the
operator activates the kill-switch or stops a live bot (the emergency path
above).

The heartbeat fields other than `ts` are optional for compatibility with an
older engine. Laravel parses them best-effort: a missing or malformed optional
field is shown as **unknown**, never as `false` or "off". Heartbeat freshness
depends only on `ts` and the TTL.

`GET /healthz` includes a `heartbeat` readiness check that reads this key and
accepts a timestamp no older than the TTL. It decodes only `ts`, so malformed
optional status fields do not fail readiness, and it never calls an exchange.
Laravel exposes the same freshness check at `GET /health/engine`, returning
`200` when fresh and `503` when missing or expired; the response is marked
`Cache-Control: no-store`.
`GET /livez` remains dependency-free.

## Runtime scheduling and shutdown

The tick scheduler reconciles once per second. With a `SchedulerSnapshotStore`
(the PostgreSQL store in production) a pass makes two bounded scheduler-input
reads: reconcile candidates before applying them, then one dispatch snapshot
with stopped bots that still need cancellation, running bots for the stale check,
due bots, live bots to sync, and feed symbols. That keeps the pass at two reads
regardless of bot count; per-bot live reconciliation, cancellation, and tick work
issue their own statements. A bot moved or stopped by reconciliation is visible
to live sync and dispatch in the same pass, and a bot paused by the stale check
is removed from that pass's dispatch lists. Stores without the snapshot
capability keep the per-concern reads. `RunScheduler` performs the startup live
discovery itself; `Reconcile` is the explicit single-pass entry point used by
tests and recovery callers. The market-data feed reuses the dispatch snapshot's
symbols instead of issuing its own periodic query.

A running bot is stale only
when both its own last successful tick and the time this engine process first
observed it running are older than `max(180s, tick_interval_seconds + 30s)`.
This per-bot restart grace means engine downtime longer than the threshold does
not pause a bot before its first post-restart tick. If ticks keep failing for
the full grace, the usual `bot.stale` / `risk.stale_bot` pause-and-cancel runs.

### Tick persistence lifecycle

A tick begins with one `TickStore.LoadTick` call. The returned `TickSnapshot`
contains the bot row, settings, strategy configuration and state, active grid
and levels, open orders, risk limits, and account risk. The tick then performs
its market, strategy, and risk work in memory.

Paper fills and their order, inventory, ledger, grid-level, and activity
changes are collected into one `TickChange`. `TickStore.CommitTick` applies
that change in one transaction with a bot row lock. Exchange HTTP calls for live
orders stay outside that transaction, and all paper fills for a tick are
committed in the same change. Other tick persistence (strategy state, settings,
grid replacement, bot timestamps, and risk-limit baselines) continues through
the store methods that own those writes. The PostgreSQL implementation lives in
`engine/internal/store/postgres`; `Runtime` holds only the store interfaces.

### Running paper configuration reconcile

A confirmed structural or capital edit to a running paper bot sets
`bots.reconcile_pending` and publishes `bot.config` with
`{"strategy_reset": true, "reconcile": true}`. Under the per-bot lock the engine
cancels open orders, resets the strategy state, clears the active grid's
`operator_canceled_at` markers, and clears
`reconcile_pending`, `cancel_retry_requested`, and `strategy_reset_pending`. If
cancellation fails, the flags stay set, new placement is blocked, and the
periodic reconcile retries. On success the next tick rebuilds the ladder from the
new configuration. These bookkeeping updates refresh the pause provenance when
the bot is paused, so the stale-pause recovery pass remains eligible.

The tick path and the paper `placeOrders` transaction both check the pending
flags. A pending or failed reconcile cannot place orders and does not update
`last_successful_tick_at`. Starting a paper bot with a pending reconcile completes
the cancel/reset first; if that fails, the start is refused and `last_error`
records the failure. The periodic reconcile selects `reconcile_pending`,
`cancel_retry_requested`, and `strategy_reset_pending`, so a lost command still
recovers. Live bots ignore reconcile requests and log them; a `bot.config` without
`reconcile` keeps the reset-only behavior.

At startup, after the pending-flag cleanup loop and before stale checks, the
engine runs one recovery pass for stale-paused paper Binance bots. The first
pass captures the startup candidates: rows with `status = paused`,
`desired_status = running`, `pause_reason = stale_tick`, no archive timestamp,
and no pending kill-switch request. Later passes only retry that captured set,
so a bot paused after startup never auto-resumes. At resume time the row must
also have `pause_reason_recorded_at = updated_at` and none of
`cancel_retry_requested`, `reconcile_pending`, or `strategy_reset_pending` set.
Live bots and every safety, user, reconciliation, live-gate, strategy-stop,
off-market grid, and tick-failure pause stay paused. A stale-tick candidate
whose initialized ladder is off scale from a fresh mark is paused with
`grid_off_market` instead of resumed. Recovery clears the pause provenance and
leaves `last_successful_tick_at` unchanged, so the first-schedule grace covers
the first tick after resume. It records a `bot.auto_resumed` activity and a
structured `bot auto-resumed` log line. If pending cleanup fails in a pass, the
startup attempt stays pending and runs again on the next reconcile.

Position-limit and invalid-order blocks are counted per placement attempt.
`risk.position_limit` records `orders_skipped` and `projected_notional`;
`risk.invalid_order` records `orders_skipped` and a per-reason breakdown.
Expected capped-sell deferrals with a positive quantity below the venue minimum
amount or notional are excluded from `risk.invalid_order`; they record an
aggregated warning `order.sell_deferred` activity with `orders_deferred` and a
per-reason breakdown, throttled for five minutes per bot. Repeats for the same
bot and event type are suppressed for five minutes.

On `SIGINT` or `SIGTERM` the engine cancels its root context, stops the HTTP
server, and drains in-flight ticks, both command consumers, the heartbeat,
market-data work, and the stale-backtest sweeper for up to **20 seconds**.
Compose sets `stop_grace_period: 25s` on the engine service so Docker waits for
that drain before forcing termination.

## Off-market center and crossed intents

The engine treats a center price at least 10x above or below the market as a
unit or decimal-place mistake. Every start or resume path with an initialized
ladder — the start command, desired-status reconciliation, and the startup
stale-tick auto-resume — compares the active grid's current center (falling back
to the configured center) with the engine-recorded mark. A missing mark, or one
older than the effective stale threshold, skips that check because a long stop
can move the market legitimately. The mark's age comes from
`settings.mark_price_at`, written with the mark on each tick; a start refreshes
`last_successful_tick_at` but not the mark. Bots stored before that timestamp
existed are treated as stale, so the start check is skipped until a tick writes
one. Uninitialized state (a fresh bot or a
strategy reset) skips the start check and is checked before its first ladder
using the tick's market price, before state persistence, `syncGrid`, or order
placement. Off scale pauses the bot with `grid_off_market`, records one
`risk.grid_off_market` event with `center_price`, `market_price`, and `ratio`,
and places nothing. A bot that is already running with an initialized ladder
when this image deploys is not re-checked; stop/start or reset it to apply the
guard.

Placement also drops any intent already crossed by the current market: a buy at
or above it, or a sell at or below it. The rule is shared by paper, live, and
replay, so identical inputs produce identical placements. One aggregated
`order.crossed_level` activity per tick records the count and sample levels, and
the tick completion record carries `crossed_intents`. Skipped levels are
retried later, while resting orders that later become crossed still fill through
the normal matcher.

## Status ownership

| Column | Writer | Rule |
| --- | --- | --- |
| `bots.desired_status` | Laravel | User intent: set on start, pause, stop, and kill-switch; `idle` on create. Added by a Laravel migration and backfilled from the old `status`. |
| `bots.status` | Go engine | Runtime state. The engine applies `desired_status` and must not set running over a pause, stop, or kill-switch, except the single startup stale-tick paper resume described above. |
| `bots.last_error` | Go engine | Runtime failure text. Laravel does not write it after the ownership migration. |
| `bots.pause_reason` | Go engine | Fixed cause of the latest pause: `stale_tick`, `risk_limit`, `protective_exit`, `daily_loss`, `kill_switch`, `reconciliation_conflict`, `tick_failure`, `live_gate`, `strategy_stop`, `unsupported_exchange`, `grid_off_market`, or `user`. Written in the same update as `status` and `last_error`; cleared on user start, stop, and successful auto-resume. Null for legacy rows. |
| `bots.pause_reason_recorded_at` | Go engine | Time the cause was recorded. Must equal `updated_at` for startup auto-resume. Bookkeeping writes that bump `updated_at` on a paused bot (cancellation retry, reconcile, strategy reset) refresh it in the same update; start, stop, and successful auto-resume clear it, while a kill-switch pause records the `kill_switch` cause and time. |

Laravel now writes only `desired_status` on start, pause, stop, and kill-switch;
it no longer writes `status`, `last_error`, or the pause-provenance columns, and
the PHP tick pipeline is no longer scheduled. The column exists so the cutover
and the Go engine have a single source of user intent.

## Audit and receipts

For v1, the Redis Stream entries plus `engine:cmd:{id}` are sufficient audit
evidence of accepted, rejected, and completed commands. **No receipt table is
added.** If a future requirement needs durable, queryable command history
independent of Redis retention, a Laravel-owned receipt migration can be added
then; the engine never runs migrations.

## Market data (cached tick price source)

`engine/internal/marketdata` implements the public Binance feed from design §5
without credentials: the `<symbol>@trade` stream,
exponential reconnect backoff, trade-id gap and quiet-period detection, a
public REST `/api/v3/ticker/price` snapshot for recovery, and periodic REST tickers while
the socket cannot connect. A degraded feed emits `marketdata.degraded` (with a
secret-free reason) and recovery emits `marketdata.recovered`.

The feed subscribes to the union of running and starting Binance bots' symbols
plus the optional `ENGINE_MARKET_DATA_SYMBOLS` watchlist. It adds a symbol when
a bot starts, removes it after the last bot using it stops, and drops the
removed symbol's cached quote. When the set becomes empty the socket is closed
and the feed is idle.

Ticks read `marketdata.PriceSource`, not the public REST endpoint directly. A
cached quote no older than `ENGINE_MARKET_DATA_STALE_AFTER` (default
`max(15s, TRADING_TICK_INTERVAL / 2)`) is used as-is. A missing or stale quote
triggers one public REST snapshot; if that also fails, the tick fails instead of
trading on an old price. Only the trade timestamp counts for staleness, so a
fresh book-ticker update cannot make an old last price look current. No market
data path reads API keys or calls a private endpoint.

The feed is **idle unless** `ENGINE_MARKET_DATA_WS_URL` and
`ENGINE_MARKET_DATA_REST_URL` are both set. Local Compose sets the public
Binance URLs and `TRADING_TICK_INTERVAL`; no symbol list is required. Without
the endpoints, ticks still use one public REST snapshot per evaluation.

## Tick telemetry

Each started tick emits exactly one structured `bot tick completed` record to
the engine log. It carries `bot_id`, `correlation_id`, `outcome`, `duration_ms`,
and counters: `orders_placed`, `orders_canceled`, `paper_fills`, `live_fills`,
`grids_created`, `grids_matched`, `grids_replaced`, `levels_created`,
`levels_matched`, `levels_replaced`, and `crossed_intents`. A failed tick also
carries `failure_type`, the Go error type. A paused tick also carries
`pause_cause`, the persisted cause.

Outcomes are `completed`, `paused`, `failed`, and `panicked`. A paused tick
triggered a pause path such as a protective exit, daily-loss limit, or closed
live gate. A failed tick records the error in `last_error`; a panic is logged
before the panic is re-raised.

The correlation ID is `tick-<bot id>-<start UnixNano>`. Activity and risk
records written by the tick carry the same ID in their context, so a fill,
cancellation, or placement warning can be tied back to the tick that produced
it.

Docker wraps the text log line in JSON. Inspect recent completions with:

```bash
docker compose -f docker-compose.prod.yml logs --tail=200 engine \
  | jq -r 'select(.log | contains("bot tick completed")) | .log'
```

## Setup plan evaluation

`POST /v1/plan/evaluate` runs the same Go strategy code used by ticks against a
non-persisted setup and returns levels, totals, errors, warnings, and the public
market data supplied by Laravel. It makes no private call and writes no bot,
grid, order, or risk row. Laravel's `POST /bots/preview` and both save requests
call it; if the engine is unreachable, preview and save fail closed and persist
nothing.

Compose does not publish the engine port. Laravel reaches it at
`ENGINE_PLAN_URL=http://engine:8080`. In production the engine refuses to start
when `APP_ENV=production`, the listener is reachable beyond loopback, and
`ENGINE_INTERNAL_TOKEN` is empty; the plan endpoint then requires
`Authorization: Bearer <token>`. Local development keeps only the warning so
the default `:8080` listener remains usable. Set the same token in the `app`
and `engine` services, and rotate it by updating both services together.
`plan-server` is a DB/Redis-free subcommand used by the Laravel contract tests:
`/engine plan-server`.

## Golden engine fixtures

The deterministic fixtures in `tests/golden/engine/` were captured from the
former PHP engine before it was removed and are now immutable baselines for the
Go tests. They cover the tick loop, grid generation and sync, paper fills, risk
and exit rules, the four strategies, credential ciphertexts, and backtests. Go
packages load them through `internal/goldenfixture`; they are not regenerated
from the code under test.

See [`../tests/golden/README.md`](../tests/golden/README.md) for the fixture
layout, coverage mapping, determinism rules (fixed clock, fixed paper fee,
`Decimal` scale 16), and the exact regeneration command.

`internal/execution` owns order admission, matching, grid reconciliation, and
portfolio accounting; `paper_fills.json` remains the matching fixture. The
runtime's due-check is the SQL scheduler in `internal/runtime`, and grid levels
are persisted directly by the runtime. `internal/decimal` matches PHP bcmath at scale 16 (truncating multiply/add,
17-digit divide rounded half-up to 16) and rejects floats.

## Backtest replay memory

Backtest runs replay at most the configured 200,000-candle window and build one
`EquityPoint` per processed candle; the saved curve is downsampled to 1,000 points.
Maximum drawdown is tracked incrementally during replay, so the engine does not
rescan the equity slice afterwards. On a cache miss the fetched window is
persisted in 5,000-row batches and released before the replay reloads, which keeps
the cold-cache peak near the warm-cache peak. Measured peaks are about 358 MB warm
and 355 MB cold against the engine container's 512 MB limit. The gated
`TestNearCapProfile` harness (`BACKTEST_PROFILE=1`, modes `engine`, `warm`, `cold`,
`helper`, `concurrent`) records the numbers; `helper` drives the fetch-persist-reload
path, and `concurrent` samples the scheduler due read while a replay is active.

## Shared execution semantics

Paper ticks and deterministic replay call the same `internal/execution` kernel,
so an order decision, fill, grid change, or inventory movement has one meaning
in both modes. Live execution consumes venue-confirmed fills but uses the same
admission, grid reconciliation, and portfolio accounting rules.

- **Admission.** A candidate order is accepted only when it is positive; a buy
  reserves its own notional and fee plus the notional and fee of every resting
  buy against free quote; projected position notional
  (`abs(base) * price + resting buy notional`) stays within the configured
  maximum; and the open-order count stays within the configured cap. Rejections
  use stable `risk.*` reasons. Capital reservation includes fees, so an order at
  the exact notional boundary may be rejected where the old fee-exclusive rule
  accepted it.
- **Risk.** Protective exits are evaluated before daily loss. A breach pauses
  the bot; a daily-loss or exit breach also cancels open orders. Risk checks
  never reject an individual order. Live and paper persist the pause and a risk
  event; replay ends in `risk_pause` or the existing terminal protective-exit
  outcome and writes no bot, risk, or activity records.
- **Fill matching.** A buy crosses when the observed price is at or below its
  limit; a sell crosses when the observed price is at or above its limit. A
  crossed order fills its full remaining quantity at the better of the limit and
  the observed price, and the fee is `price * quantity * fee_rate`.
- **Grid reconciliation.** An exact ladder match makes no change. Any other
  ladder cancels every open order from the previous grid and places the full
  desired ladder, including prices shared by both ladders.
- **Portfolio accounting.** Buys update weighted average entry; sells realize
  profit or loss against that average. Quote-denominated fees reduce quote
  inventory; base-denominated fees reduce base inventory (buys receive
  `quantity - fee`; sells dispose `quantity + fee`), reduce realized profit or
  loss at fill-price value on buys and average-entry cost on sells, and increase
  fees paid at fill-price value; third-asset fees are recorded only. Paper and
  replay start flat with the allocated quote capital; live starts from the bot's
  loaded inventory.

Live fills are sourced from venue trade records for each filled order. Each
trade is persisted once under an order-scoped fill identifier with its reported
fee and fee asset; a failed or empty trade lookup leaves the fill pending rather
than fabricating a fallback fee. A live fill's disarm identity comes from its
joined grid level's plan-level price (falling back to the order price when there
is no grid level), so venue order-price rounding does not mismatch the plan
price used by the strategy. Legacy disarm entries written at venue-rounded
prices are normalized to the active grid's plan prices before pending fills,
pruning, or strategy evaluation. Live sell placement caps the submitted quantity
to the lesser of local unreserved base after fees and venue free base minus
sells placed earlier in the placement batch, floors to the venue amount step,
and skips below venue minimums; an unreadable balance defers sells for that
placement pass. A positive capped sell skipped below the venue minimum amount
or notional is an expected deferral recorded as a throttled warning
`order.sell_deferred` activity, not a critical `risk.invalid_order` event; a cap
that rounds to zero stays silent.

The live-enabled gate, credential check, balance check, confirmation string,
kill switch, and auto-resume rules stay outside the kernel.

## Risk gates and credential decryption

Risk checks live with the path that acts on them: the runtime's live path
enforces `TRADING_LIVE_ENABLED`, the exact start confirmation, and the free
quote balance; the tick path enforces position notional, open-order and
sell-inventory limits, per-bot and account-wide daily loss, protective exits,
and the consecutive-failure threshold; the exchange factory enforces
`TRADING_EXCHANGES` at start and placement. Limits resolve bot override →
account → default per column, and the tick fails closed when account realized
P&L or a day-start baseline cannot be read.

`internal/execution` contains the pure protective-exit rule evaluator
(`ExitRules`) used by both the tick path and replay: stop-loss, take-profit, and
range exits in that precedence, pause/cancel only, no market flatten, and no
automatic resume. It is proven against the `exit_guard` cases in
`tests/golden/engine/risk.json`. The former in-memory guard monitors were
removed once the SQL runtime path became authoritative.

`internal/credentials` implements the same AES-256-CBC payload as Eloquent
`encrypted` / `Crypt::encryptString` (HMAC-SHA256 MAC, JSON
`iv`/`value`/`mac`/`tag`, no PHP serialization, current then previous keys) and
is proven against the committed stub ciphertexts in
`tests/golden/engine/credentials_ciphertext.json`. It never reads `APP_KEY` or
`.env`; callers supply the key, and `Redact` / `SafeError` keep it out of logs.

Live clients are reused per bot. `main` creates one `*http.Client` with bounded
transport limits and injects it through `exchange.Factory`, so every venue
adapter shares the connection pool. `runtime.ClientCache` keeps a client per bot
and checks a fingerprint of the venue, testnet flag, and encrypted credential
columns on each call; rotating a credential rebuilds the client without a
restart. The rules endpoint is cached per symbol for one hour with a
single-flight miss, and the cache is scoped to the client so a replacement
refetches.

## Local verification

The repository root is mounted so Go tests can read the committed fixtures:

```bash
cd engine
make test

# equivalent from the repository root
docker run --rm -v "$PWD:/src" -w /src/engine \
  -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod \
  golang:1.24-alpine go test ./...
```

The Go tests use `miniredis`, fake WebSocket servers, and `httptest`. They do
not call an exchange, need no credentials, and do not require the Compose Redis
or a live Postgres. See `engine/README.md` for the current process layout and
configuration.
