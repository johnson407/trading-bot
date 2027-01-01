# Live Trading Runbook

This runbook is the go-live and recovery procedure for real-money trading. Paper
trading is the default and needs none of these steps. Live trading is off unless
an operator deliberately enables the single production gate and then completes
the sequence below.

The go-live sequence uses a **pre-live testnet drill environment**, then returns
the production stack to a clean production baseline in place (or tears down a
dedicated non-production drill stack). The drill phase is not production: it
must hold no real-money exchange credentials, no real exchange account, and no
real-money portfolio. Paper bots and the operator login do not count as real.
If any real credential, account, or portfolio exists, use a dedicated
non-production stack instead. The production baseline's database, `APP_KEY`,
owner, real credential, and risk limits are preserved across cleanup; no
destructive volume reset is required.

The named escalation owner for every canary, live safety pause, and rollback is
the repository owner, GitHub `@johnson407`. Do not enable live trading when that
owner is unavailable.

Related documents: [deployment.md](deployment.md), [security.md](security.md),
[runtime.md](runtime.md), [risk.md](risk.md), and [engine.md](engine.md).

## Non-negotiable rules

- The production `.env` is the only production live-gate source. The application
  reads `config('trading.live_enabled')`; the engine reads the same environment
  value and reports it in the heartbeat as `live_trading`.
- During the pre-live drill phase, the same NAS `.env` is the only drill gate
  source and is set true for that phase only. There is no separate gate and no
  per-service override. The production baseline returns it to false.
- Production stays at `TRADING_LIVE_ENABLED=false` during every deployment and
after in-place baseline cleanup. The only gate-true periods are the documented
drill phase and the post-decision canary period.
- Deployment and code changes never set the gate or sandbox true in a checked-in
  file. Never edit `docker-compose.prod.yml` to enable live trading.
- `TRADING_EXCHANGE_SANDBOX` is a global engine switch, not a per-credential
  switch. It is true for the drill phase and false for the production baseline
  and canary. A credential marked `testnet` still routes to testnet even when the
  sandbox is false, so the canary credential must also have `testnet = false`.
- Safety pauses cancel pending, open, and partially filled orders and never
  submit a market or liquidation order. Inventory is left for the operator.
- Manual flattening is the only liquidation policy. The engine never does it
  automatically.
- Deploy and verify `fix-engine-alert-delivery` first. Its scheduler scanner and
  heartbeat alert must be running before the gate is enabled.
- Only one live bot may use an exchange credential. Stop the old bot before
  starting a replacement.
- Any publicly reachable deployment uses HTTPS and HSTS. A private-LAN
  deployment may use plain HTTP only when `APP_URL` is a private or loopback
  address and the port is not exposed publicly; `live:preflight` accepts that
  case and blocks public HTTP.
- The NAS `.env` is mode `600`. The local bind-mounted development stack uses
  `644`; never copy the local mode to the NAS. Production containers receive
  variables through `env_file`, so `www-data` does not need to read the file.

## Go-live sequence

Complete these steps in order. Do not skip ahead and do not start a second live
bot while the canary is running.

1. Confirm the production gate is false, deploy the canary image with live still
   disabled using the same `sudo ./deploy.sh sha-<commit>` as the drill section,
   and run `php artisan live:preflight --pre-enable` until it exits zero.
   Resolve every non-gate blocker before continuing.
2. Open the drill environment (a **dedicated non-production stack** whenever the
   production stack holds any real credential, account, or portfolio; otherwise
   the NAS stack is allowed only while it holds none) and complete every drill
   in [the drill matrix](#binance-testnet-drill-matrix) with evidence.
3. Run **in-place cleanup** to the production baseline and complete the baseline
   cleanup record. Preserve production database volumes, `APP_KEY`, owner, real
   credential, and risk limits; remove drill/testnet bots, orders, and
   credentials, restore production market-data URLs and gate/sandbox false, and
   reconcile or flatten inventory. Tear down only a dedicated drill stack.
4. **Bootstrap or confirm production** with the owner account, real credential,
   canary bot, and risk limits, then run the authoritative
   `live:preflight --pre-enable` on that populated baseline.
5. **Enable the gate** as a named operator decision, set sandbox false, recreate
   the gate-reading services, and run the default preflight.
6. **Start the canary** inside the numeric cap and observe it for the full
   window.

**Fail-safe:** If the final default `live:preflight` fails after you enable the
gate, set `TRADING_LIVE_ENABLED=false` immediately and stop. Do not retry, do not
start a bot, and do not "fix forward" while the gate is open.

## 1. Pre-enablement preflight: `live:preflight --pre-enable`

Run the read-only preflight in the application container on the NAS:

```sh
cd /share/Docker/trading-bot
docker compose -f docker-compose.prod.yml exec app \
    php artisan live:preflight --pre-enable
```

This mode expects the live gate to be closed. A closed application gate and a
matching engine heartbeat with `live_trading: false` are expected and reported as
passing. Every other check still blocks. The command exits non-zero on any
failure and names the check and its remediation; it never changes a bot, order,
credential, or kill-switch row.

| # | Required check | Passing condition | Remediation when failing |
| --- | --- | --- | --- |
| 1 | Application live gate | `config('trading.live_enabled')` matches this mode: false for `--pre-enable`, true for default mode | Set `TRADING_LIVE_ENABLED` in `.env` and recreate the services |
| 2 | Engine heartbeat freshness | `engine:heartbeat` is present and no older than its 10-second TTL | Start or restart `engine`; check its logs and healthcheck |
| 3 | Engine live flag | Heartbeat reports the live value this mode expects | Fix the engine's `TRADING_LIVE_ENABLED` source and recreate it |
| 4 | App/engine gate match | Heartbeat `live_trading` equals `config('trading.live_enabled')` | Recreate app and engine from the same `.env`; never override one service |
| 5 | Transport security | Outside local/testing, `APP_URL` uses HTTPS, or a private/loopback LAN address that is not publicly exposed | Use an HTTPS origin for public access, or a private LAN address with no public port forwarding |
| 6 | Horizon | `php artisan horizon:status` reports running | Start or restart `horizon` and check its logs |
| 7 | Scheduler heartbeat | The scheduler heartbeat is present and no older than the three-minute grace | Start or restart `scheduler`; confirm `schedule:work` is the command |
| 8 | Conflicting live credentials | No credential, and no user/exchange/effective-testnet slot, has more than one active live bot | Stop or archive the other bot, then rerun the preflight |

The command output also links to this runbook. Record the full output in the
go-live evidence bundle. Do not enable the gate until every line passes. The
preflight run on the **populated production baseline after in-place cleanup** is
the authoritative one; the pre-drill run only validates the deployment.

### Both preflight modes

| Mode | Command | Gate expectation | Use |
| --- | --- | --- | --- |
| Pre-enablement | `php artisan live:preflight --pre-enable` | Application gate false and matching engine heartbeat false are expected; all other checks must pass | Immediately after deployment, after in-place cleanup, and before any gate change |
| Default | `php artisan live:preflight` | Requires both the application gate and the engine heartbeat enabled and matching; exits non-zero otherwise | After the named enablement decision and immediately before starting the canary |

## 2. Pre-live testnet drill phase

### Eligibility and safety boundary

The NAS stack may run this phase only while it holds:

- no real-money exchange credentials;
- no real exchange account; and
- no real-money portfolio.

Paper bots and the operator login are not real. If any of the three appears
before cleanup, stop the drill phase, close the gate, and use a dedicated
non-production stack instead. Do not continue with real credentials present.

During the phase the stack runs the exact image tag intended for the canary,
uses testnet-only credentials, sets the live gate true, and sets the sandbox
true. No production key is present. The phase ends at the in-place cleanup in
[In-place cleanup and production baseline](#3-in-place-cleanup-and-production-baseline).

### Pin the image and prepare the drill `.env`

Pin the stack to the exact canary image. Do not drill on `latest`.

```sh
cd /share/Docker/trading-bot
sudo ./deploy.sh sha-<commit>
sudo cat .desired-tag
```

`.desired-tag` must show the same `sha-<commit>` that will run the canary. Run
manual `deploy.sh` commands as the poll/root identity with `sudo`, because the
poll owns `deploy.log`, `.desired-tag`, `.last-good`, `.hold`, and
`.deploy.lockfile`. Manual `docker compose` commands still run as
`johnson-admin` and read the operator-owned `.env`.

Suspend the automatic five-minute `deploy.sh` poll (cron or QTS task) before
changing the gate, and clear any `.hold` file. A poll can redeploy, restart, or
roll back the stack mid-drill and invalidate the evidence. Keep it suspended
through in-place cleanup; re-enable it only after the production baseline is
verified. On the QTS cron path:

```sh
sudo sed -i '/deploy\.sh/ s/^/# /' /etc/config/crontab
sudo cp /etc/config/crontab /tmp/cron/crontabs/admin
sudo chown 0:0 /tmp/cron/crontabs/admin
sudo chmod 600 /tmp/cron/crontabs/admin
sudo /etc/init.d/crond.sh restart
! grep -q '^[^#].*deploy\.sh' /tmp/cron/crontabs/admin
rm -f .hold
test ! -e .hold
```

`deploy.sh` exports `IMAGE_TAG` only for its own Compose command; direct
`docker compose` commands fall back to `latest` unless the same tag is in the
`.env`. Set the drill values in the NAS `.env`, including the exact image tag,
before running any direct Compose command:

```dotenv
IMAGE_TAG=sha-<commit>
TRADING_LIVE_ENABLED=true
TRADING_EXCHANGE_SANDBOX=true
ENGINE_MARKET_DATA_WS_URL=wss://stream.testnet.binance.vision/ws
ENGINE_MARKET_DATA_REST_URL=https://testnet.binance.vision
```

Keep the file at mode `600`, owned by the SSH operator `johnson-admin` so the
manual Compose commands can read it. The QTS `admin` poll must be able to read
the same file; it runs as root on the tested NAS. If it does not, grant read
access with an ACL, for example `sudo setfacl -m u:admin:r .env`; if ACLs are
unavailable, run the poll as `johnson-admin` or root, or use a group with read
access. Verify Compose sees the image tag and drill values, then recreate the
gate-reading services:

```sh
sudo chown johnson-admin .env
chmod 600 .env
ls -ln .env
# If the poll account is not root: sudo setfacl -m u:admin:r .env
docker compose -f docker-compose.prod.yml config | \
    grep -E 'image:|TRADING_LIVE_ENABLED|TRADING_EXCHANGE_SANDBOX|ENGINE_MARKET_DATA'
docker compose -f docker-compose.prod.yml up -d --force-recreate \
    app engine horizon scheduler nginx
```

Recreate `nginx` with the app: it caches the app container IP and otherwise
returns 502 after the app is recreated. The `image:` line must match
`.desired-tag`. Keep the redacted output for the drill evidence.

### Create the drill identity

Through the normal UI, using testnet values only:

1. Register a primary drill user. Do not copy a production user or production
   data.
2. Add a Binance **testnet** credential with a non-secret label. The credential
   row must have `testnet = true`.
3. Fund the testnet spot wallet with enough quote balance to cover the drill
   bot's `capital_allocation`.
4. Create the drill bot in live mode with the strategy and risk limits for the
   drills. Type the exact `<bot name> on Binance` confirmation at creation; the
   same confirmation is required again at start. Do not start it until the start
   recipe.
5. Register a **second drill user** with its own Binance testnet credential and
   a dedicated live bot for independent drills. Create that bot in live mode
   with the exact `<bot name> on Binance` confirmation; the same confirmation is
   required again at start. The application allows multiple labeled credentials
   per user and exchange, but a paused live bot blocks another live bot for the
   same user, exchange, and effective testnet mode. Relabeling is allowed while
   a bot is bound; changing the bound credential's exchange, testnet flag, keys,
   or revocation is refused until the bot is stopped and all of its pending,
   open, or partially filled orders are canceled. Changing the binding also
   requires a bot with no fills: once the bot has traded, create a new bot for
   the replacement credential so its inventory is not carried into another
   account.
6. Confirm no real credential is present.

```sh
# Must print 0: no non-testnet credential exists on the drill stack.
docker compose -f docker-compose.prod.yml exec app \
    php artisan tinker --execute="echo App\Models\ExchangeCredential::where('testnet', false)->count();"

# Must be at least 2: the primary and second drill users each have a testnet
# credential. The invalid-credentials user adds a third later.
docker compose -f docker-compose.prod.yml exec app \
    php artisan tinker --execute="echo App\Models\ExchangeCredential::where('testnet', true)->count();"
```

Record the non-secret credential label, the bot name, and the funded balance
relative to `capital_allocation`. Never record keys, secrets, or full account
numbers.

### Verify the gate and sandbox

```sh
# Application gate must print true.
docker compose -f docker-compose.prod.yml exec app \
    php artisan tinker --execute="echo config('trading.live_enabled') ? 'true' : 'false';"

# Application sandbox must print true.
docker compose -f docker-compose.prod.yml exec app \
    php artisan tinker --execute="echo config('trading.exchange.sandbox') ? 'true' : 'false';"

# Compose must show gate true and sandbox true for the engine.
docker compose -f docker-compose.prod.yml config | \
    grep -E 'TRADING_LIVE_ENABLED|TRADING_EXCHANGE_SANDBOX|ENGINE_MARKET_DATA'

# Engine startup log must show exchange_sandbox=true.
docker compose -f docker-compose.prod.yml logs engine | \
    grep exchange_sandbox | tail -1

# Heartbeat must show live_trading true and a fresh timestamp. The shell does
# not source .env, so read APP_PORT from it first.
APP_PORT=$(sed -n 's/^APP_PORT=//p' .env)
APP_PORT=${APP_PORT:-8000}
curl -fsS "http://127.0.0.1:${APP_PORT}/health/engine"
```

If any check disagrees, stop and fix the same `.env` source. Do not override one
service.

### Pre-drill checklist

- [ ] Eligibility: no real-money exchange credential, no real exchange account,
      and no real-money portfolio on the stack. Verify with the two tinker counts
      above (`testnet = false` must be 0; `testnet = true` at least 2).
- [ ] The automatic `deploy.sh` poll is suspended: the active spool has no
      uncommented poll (`! grep -q '^[^#].*deploy\.sh' /tmp/cron/crontabs/admin`)
      and no `.hold` file remains (`test ! -e .hold`).
- [ ] `.desired-tag`, `IMAGE_TAG` in `.env`, and the running image all show the
      canary `sha-<commit>`; `docker compose config | grep 'image:'` shows the
      tag and never `latest`.
- [ ] The drill credential and the second drill user's credential both have
      `testnet = true`; no `testnet = false` credential exists.
- [ ] Funded testnet quote balance covers `capital_allocation` for both drill
      bots.
- [ ] Gate true and sandbox true are verified in Compose, the application config,
      and the engine startup log.
- [ ] Heartbeat is fresh and reports `"live_trading":true`.
- [ ] `live:preflight --pre-enable` is not used to prove the open drill gate; the
      scheduler heartbeat check is verified with the runbook's preflight and
      `alerts:check-engine-heartbeat`.
- [ ] The managed alert watcher `/share/Docker/trading-bot/alert-watch.sh` is
      scheduled once per minute from `/etc/config/crontab` with the active spool
      synced, `sudo ./alert-watch.sh --check` exits zero, and critical
      `AlertMail` output is appended to `/share/Docker/trading-bot-alerts.log`.
      Email delivery is not required; the watched log is the alert channel.
- [ ] The evidence bundle is outside the Compose project and volume path and has
      room for logs and exports (`df -h`).
- [ ] `free -m` and `docker stats --no-stream` leave at least 1 GB free. Do not
      stop production services to create headroom.
- [ ] NAS `.env` is mode `600` and owned by the SSH operator `johnson-admin`;
      `ls -ln .env` confirms both, and the QTS `admin` poll can read it (root or
      an ACL).
- [ ] Manual `deploy.sh` commands will run as the poll/root identity
      (`sudo ./deploy.sh ...`), so the root-owned `deploy.log`, `.desired-tag`,
      `.last-good`, `.hold`, and `.deploy.lockfile` remain writable.
- [ ] The baseline cleanup record, evidence path, second drill user, and
      production bootstrap inputs are ready before cleanup.
- [ ] No real credential, account, or portfolio will be added during the phase.

### Binance testnet drill matrix

Every drill runs against Binance testnet only, with testnet credentials, sandbox
mode on, and no production keys. Testnet is not a substitute for the canary, but
real-money enablement is not allowed until every row is recorded and passes.

| Drill | Action | Expected result | Evidence to record |
| --- | --- | --- | --- |
| Start | Start a testnet live bot with the exact `<bot name> on <exchange>` confirmation | Engine status becomes running, heartbeat stays fresh, and no paper fallback occurs | Command response, bot status, heartbeat JSON, engine log lines |
| Ladder placement | Let the bot place its first ladder | Only limit orders appear, with the expected sides, prices, and quantities | Exchange open-orders export plus local `orders` rows |
| Fill | Let one resting order fill | Fill is persisted once, inventory and P&L update once, and the grid advances | Fill ID, order ID, before/after balances |
| Partial fill | Fill part of one order | Order remains partially filled with the correct remaining quantity; no duplicate fill | Order status, fill quantity, local remaining quantity |
| Cancel | Cancel one resting order from the dashboard | Exchange and local state both become canceled; no replacement order appears | Order ID, cancel response, post-cancel open orders |
| Kill switch | Activate the kill switch during live testnet activity | Every bot pauses, all pending/open/partially-filled orders cancel, zero market or liquidation orders appear, and inventory is unchanged | Activity log, order export, before/after base and quote balances |
| Restart with resting orders | Restart the engine while testnet orders are open | Every resting order is reconciled; only unmatched orders with no local record are canceled | Pre/post open orders, reconciliation log, unmatched-order list |
| Invalid credentials | Use a deliberately invalid key/secret on a separate drill user's testnet bot | Start is refused or the bot pauses with a clear credential error; no orders are placed | Error text, risk/alert event, engine log |
| Stale feed | Block the public market-data feed while the private order API remains reachable | After three consecutive failed ticks the bot pauses with `tick_failure` and cancels orders; no old price is used | Pause reason, activity/risk event, engine log timing, order export |
| Daily-loss pause | Exceed the configured daily-loss limit in testnet | Bot pauses with `daily_loss`, cancels orders, and never liquidates inventory | `risk.daily_loss_limit` event, order export, unchanged balances |
| Manual flatten | Follow [Manual flatten](#manual-flatten) on remaining testnet inventory | Orders are limit-only, quantity comes from exchange free balance, and final balances are verified | Order IDs, prices, before/after free balances, screenshots |

A safety pause never resumes automatically. Record the reason and resume only
through the dashboard's exact confirmation. Do not start a fresh bot on the same
credential while the paused bot exists: stop the paused bot first, or use the
second drill user's bot. Record the resume time and the confirmation.

### Drill induction recipes

Use normal exchange and Compose controls. Do not add application test hooks, do
not use market orders, and do not block the private order API.

#### Start

Preconditions: gate true, sandbox true, testnet credential, funded wallet, and
the canary image running. Start the bot in the dashboard and type the exact
`<bot name> on Binance` confirmation. Record the literal confirmation text, the
response, and the bot status. If the bot starts in paper mode, the drill fails;
stop and fix the mode.

#### Ladder placement

Let the first tick complete. Export the exchange open orders for the symbol and
compare sides, prices, and quantities with the local `orders` rows. Every order
must be a limit order. Record the export and the local rows.

#### Fill

Use a second Binance testnet account. Place a small **limit IOC** counter-order
at or through the drill bot's resting price. For a resting buy, the counter-order
sells the same quantity; for a resting sell, it buys the same quantity. Never use
a market order. A quantity equal to the resting quantity produces a full fill.
Record the order and fill IDs and the before/after balances.

#### Partial fill

Repeat the fill recipe with a counter-order quantity **smaller** than the
resting quantity. The resting order must remain `partially_filled` with the
correct remaining quantity and no duplicate fill. If testnet matching does not
produce a partial fill, repeat with a smaller quantity; do not mark the drill
pass without the observation.

#### Cancel

Cancel one resting order from the dashboard. Confirm the exchange and the local
row both show canceled, and confirm no replacement order appears. The engine
marks the level operator-canceled; later ticks do not replace it until a grid
rebuild or strategy reset (paper bots may also use a running-paper reconcile). A
plain stop/start preserves the cancel. Canceling the sell placed after a buy fill
leaves the buy level disarmed and the remaining inventory is not auto-sold;
rebuild or reset the grid (paper bots may reconcile) to offer that exit again.
Record the order ID, the cancel response, and the post-cancel open orders.

#### Kill switch

With testnet orders open, activate the kill switch in the dashboard. Every bot
must pause; pending, open, and partially filled orders must cancel; no market or
liquidation order may appear; inventory must be unchanged. Record the activity
log, order export, and before/after balances.

#### Restart with resting orders

Export the exchange open orders before restarting. Restart the engine and wait
for a fresh heartbeat. Compare every exchange order's client order ID with an
open or partially filled local `orders` row. Cancel only orders with no matching
local record. Do not treat the bot as healthy until the local and exchange views
agree. Record the pre/post open orders, reconciliation log, and unmatched list.

#### Invalid credentials

Register a **separate drill user** for this recipe, or use a dedicated labeled
deliberately-bad **testnet** credential on an isolated drill user. Do not point
this recipe at a good credential: revocation and replacement guards protect an
active bot, but the deliberately bad key must never be able to replace a working
real credential. Add a Binance **testnet** credential with a deliberately wrong
secret, fund no real balance, and create a live bot with the exact
`<bot name> on Binance` confirmation. The start must be refused, or the bot must
pause with a clear credential error, and no orders may be placed. Record the
error text, risk/alert event, and engine log, then stop the bad bot before
revoking the bad credential.

#### Stale feed

Keep the private order API reachable and point only the public market data at a
closed local endpoint:

```sh
# In the NAS .env, temporarily:
ENGINE_MARKET_DATA_WS_URL=wss://127.0.0.1:9/ws
ENGINE_MARKET_DATA_REST_URL=https://127.0.0.1:9/api

docker compose -f docker-compose.prod.yml up -d --force-recreate engine
```

With the default tick interval, the third consecutive failed tick pauses the bot
with `tick_failure` and cancels its orders. The 180-second `stale_tick` check does
not fire first under the default cadence. The expected observation is
`tick_failure`, never `stale_tick`; do not record `stale_tick` for this recipe. If a true `stale_tick` pause is required, document a scheduler-stall
method or an exact tick interval where the 180-second check fires before the
third failure.

Restore the testnet market-data URLs and recreate the engine. The bot remains
paused; resume the same bot through the dashboard confirmation. Do not create a
replacement live bot in the same user, exchange, and effective testnet slot
while the paused bot exists: the one-live-bot rule blocks it. If the bot cannot
be resumed, stop it first or use the second drill user's bot. Record the pause
reason, activity/risk event, log timing, order export, and resume confirmation.

#### Daily-loss pause

Use the **second drill user's dedicated bot**, not the primary bot that may be
paused from an earlier drill. A paused live bot blocks a new live bot in the
same credential. Unset stop-loss and take-profit, place range guards outside the
induced move, and avoid unfilled lower grid buys. Set the smallest daily-loss
limit the application accepts. Fill one buy, then use the second testnet account
to move the mark below the average entry with a crossing **limit** order until
the unrealized loss exceeds the limit. The next tick must pause with
`daily_loss`, cancel orders, and leave inventory unchanged. The risk event must
be `risk.daily_loss_limit`, not `protective_exit`.

If a protective exit fires first, the drill setup is wrong; reset the bot and
repeat. Record the risk event, pause reason, order export, and balances.

#### Manual flatten

Follow [Manual flatten](#manual-flatten) on the remaining testnet inventory. Use
a **Spot limit order with IOC time-in-force** and take the quantity from the
**exchange free balance**; never use a market order. Record the symbol, limit IOC
orders, exchange free-balance quantity, prices, order IDs, before/after
balances, and zero open orders.

### Evidence record template

Copy this table per drill and keep it with the release evidence. A drill without
a date, build tag, and artifact link is not evidence.

| Field | Value |
| --- | --- |
| Drill | One row name from the matrix |
| Date and time (UTC) | `YYYY-MM-DDTHH:MM:SSZ` |
| Operator | GitHub handle or full name |
| Drill host and phase | `NAS pre-live`, Compose project and host |
| Build tag | `sha-<commit>` from the running image |
| Running image ID | `docker inspect` image ID for the running app/engine |
| Exact confirmation text | The literal `<bot name> on Binance` text used |
| Environment | Binance testnet, `TRADING_EXCHANGE_SANDBOX=true` |
| Gate value | `true` |
| Sandbox value | `true` |
| Credential label(s) and testnet flag | Non-secret label(s); drill credential `testnet=true` |
| Induction method | Recipe name and the action taken |
| Expected result | Copied from the matrix |
| Observed result | Factual result, including any deviation |
| Order / fill IDs | Exchange and local identifiers |
| Artifact | Path or URL to logs, exports, and screenshots |
| Result | Pass or fail; a fail blocks go-live |

### Evidence bundle and exact-tag rule

Store the bundle outside the Compose project and its volumes, for example:

```text
/share/Docker/trading-bot-evidence/sha-<commit>/
  drills/
    start.md
    ladder-placement.md
    ...
  baseline-cleanup-record.md
  production-bootstrap.md
  go-live-decision.md
  preflight/
```

The bundle must survive cleanup and any dedicated drill stack teardown. Evidence
must come from the exact image tag that will run the canary. Any new canary image tag requires **all 11 drills**
to be repeated, and a change to the live-order path always produces a new canary
tag. For example, evidence from `4b31e2f` cannot cover `0bebdf3` after the #58
live-order scheduler rewrite.

Never store keys, secrets, full account numbers, or unredacted `docker compose
config` output in the bundle. Redact the config to the image tag, gate and
sandbox values, and project/volume names. Balances are recorded only as needed
for the canary cap calculation.

## 3. In-place cleanup and production baseline

A destructive volume reset is **not required**. Preserve the production
database, `APP_KEY`, production owner account, real credential, and risk limits
across drill and canary cleanup. Cleanup removes only drill/testnet bots,
orders, and credentials (or tears down a dedicated non-production drill stack)
and restores the production configuration in place.

### Cleanup after the testnet drill phase

Copy the drill evidence out first; it lives outside the stack path.

**If drills ran on a dedicated non-production stack:** tear down only that
dedicated stack after copying its evidence:

```sh
cd /share/Docker/<dedicated-drill-stack>
docker compose -f docker-compose.prod.yml down -v
```

Do **not** remove the production stack's volumes or `.env`. The production stack
keeps its owner, real credential, database, `APP_KEY`, and risk limits.

**If drills ran on the shared NAS stack** (allowed only while it held no
real-money credential, account, or portfolio): return that stack to the
production baseline in place:

1. Stop every drill bot and cancel any pending, open, or partially filled
   orders locally and on the exchange.
2. Flatten remaining base inventory with [Manual flatten](#manual-flatten), or
   record only dust below `MIN_NOTIONAL`; verify inventory reconciles.
3. Revoke or delete the drill users, drill bots/orders, and testnet credentials.
   Confirm no testnet credential remains.
4. Edit the NAS `.env` in place; never copy a drill `.env`:

   ```dotenv
   IMAGE_TAG=sha-<commit>
   APP_ENV=production
   APP_URL=http://<lan-host>:8000
   # Public deployment: replace with https://<public-host> and terminate TLS.
   TRADING_LIVE_ENABLED=false
   TRADING_EXCHANGE_SANDBOX=false
   ENGINE_MARKET_DATA_WS_URL=wss://stream.binance.com:9443/ws
   ENGINE_MARKET_DATA_REST_URL=https://api.binance.com
   ```

   Keep the existing database values, Redis values, engine internal token, and
   `APP_KEY`. Rotate `APP_KEY` only when intentionally resetting the account
   database, never as a routine cleanup step. Keep the NAS `.env` at mode `600`,
   owned by the SSH operator `johnson-admin`; the QTS `admin` poll must also be
   able to read it (root or an ACL). `MAIL_MAILER=log` is acceptable when the
   managed alert watcher (`/share/Docker/trading-bot/alert-watch.sh` with
   `sudo ./alert-watch.sh --check`) is the alert channel.

   ```sh
   sudo chown johnson-admin .env
   chmod 600 .env
   ls -ln .env
   # If the poll account is not root: sudo setfacl -m u:admin:r .env
   ```

5. Recreate the gate-reading services together:

   ```sh
   docker compose -f docker-compose.prod.yml up -d --force-recreate \
       app engine horizon scheduler nginx
   ```

### Verify the production baseline

```sh
docker compose -f docker-compose.prod.yml config | \
    grep -E 'APP_ENV|APP_URL|TRADING_LIVE_ENABLED|TRADING_EXCHANGE_SANDBOX|ENGINE_MARKET_DATA|image:'
```

The output must show `APP_ENV: production`, the production `APP_URL`, gate false,
sandbox false, production market-data endpoints, and the canary image tag. If
any testnet URL or drill value appears, stop and fix the `.env`; do not start.

Start or confirm the stack is healthy and verify the baseline state:

```sh
docker compose -f docker-compose.prod.yml up -d --wait
docker compose -f docker-compose.prod.yml exec app \
    php artisan tinker --execute="echo 'users='.DB::table('users')->count().' bots='.DB::table('bots')->count().' orders='.DB::table('orders')->count().' credentials='.DB::table('exchange_credentials')->count().' inventory='.DB::table('inventory_ledger_entries')->count();"
```

A brand-new baseline must show all zeroes. A preserved production baseline must
record its actual counts and confirm: zero running or paused bots, zero pending,
open, or partially filled local and exchange orders, zero testnet credentials,
the expected real production credential(s) preserved, and inventory reconciled
or flattened to dust below `MIN_NOTIONAL`. Do not delete production data just to
make counts zero.

Re-enable the deploy poll only after the production baseline is verified:

```sh
sudo sed -i '/deploy\.sh/ s/^# //' /etc/config/crontab
sudo cp /etc/config/crontab /tmp/cron/crontabs/admin
sudo chown 0:0 /tmp/cron/crontabs/admin
sudo chmod 600 /tmp/cron/crontabs/admin
sudo /etc/init.d/crond.sh restart
grep -q '^[^#].*deploy\.sh' /tmp/cron/crontabs/admin
test ! -e .hold
```

### Baseline cleanup record

Complete the cleanup fields in `baseline-cleanup-record.md` **before** the
production bootstrap or authoritative preflight. The authoritative preflight
runs later, after the populated baseline exists, so its result belongs in the
separate preflight record below.

| Field | Value |
| --- | --- |
| Cleanup start (UTC) | `YYYY-MM-DDTHH:MM:SSZ` |
| Cleanup finish (UTC) | `YYYY-MM-DDTHH:MM:SSZ` |
| Operator | GitHub handle or full name |
| Cleanup method | `in-place` or `dedicated drill stack teardown` |
| Production credentials preserved | Yes/No; non-secret labels and counts |
| `APP_KEY` | Preserved (or rotated only for an intentional fresh reset; never the key) |
| Volumes removed | Production volumes: `none`; dedicated drill stack volumes removed: names or `none` |
| NAS `.env` mode | `600` |
| Deploy poll suspended | Yes; cron/QTS task disabled and `.hold` cleared |
| Baseline counts | Actual `users`, `bots`, `orders`, `credentials`, `inventory` counts (all zero for a new baseline) |
| Testnet credentials remaining | `0` |
| Real credentials | Expected count and non-secret labels |
| Bot/order/inventory state | `0` running/paused bots; `0` open local and exchange orders; flatten or dust result |
| Production gate | `false` |
| Production sandbox | `false` |
| Production market data | Actual `wss://stream.binance.com:9443/ws` and `https://api.binance.com` values |
| `APP_ENV` | `production` |
| `APP_URL` | Actual production URL; HTTPS for public access, private-LAN HTTP allowed |
| `IMAGE_TAG` / running image | `sha-<commit>` and the running image ID |
| Alert watcher | `alert-watch.sh` scheduled once per minute, `--check` passing, durable offset state present; email delivery not required |
| Notes | Any deviation |

### Production bootstrap

After the production baseline is verified (new baseline or preserved existing
baseline):

1. Confirm the production owner account can log in, or register it through
   registration or the explicit first-account command on a new baseline.
2. Confirm the preserved real Binance credential with `testnet = false` (or add
   one on a new baseline) with a non-secret label and funded spot balance.
   Withdrawals stay disabled. Do not re-enter keys when the credential is
   already preserved.
3. Confirm or set the production risk limits and create/confirm the canary bot
   in live mode with the chosen strategy and an allocation inside the canary
   cap. Type the exact `<bot name> on Binance` confirmation at creation; the
   same confirmation is required again at start. Do **not** start it.
4. Confirm the canary bot is stopped and its credential is not testnet.
5. Run the authoritative preflight on this populated baseline:

```sh
docker compose -f docker-compose.prod.yml exec app \
    php artisan live:preflight --pre-enable
```

The preflight must exit zero. It now sees the production identity, real
credential, canary bot, and risk limits. If it fails, fix the blocker; do not
enable the gate.

Record the non-secret credential label, bot name, stopped state, risk limits, and
the authoritative preflight output in `production-bootstrap.md`. Starting the
bot later requires the exact `<bot name> on <exchange>` confirmation.

### Authoritative preflight record

Complete this after the populated baseline exists and the preflight has run.
The baseline cleanup record and this preflight record must both be complete
before the named enablement decision.

| Field | Value |
| --- | --- |
| Preflight time (UTC) | `YYYY-MM-DDTHH:MM:SSZ` |
| Operator | GitHub handle or full name |
| Command | `php artisan live:preflight --pre-enable` |
| Exit status | `0` |
| Redacted output | Path under the evidence bundle's `preflight/` directory |
| Population checked | Production owner, real credential `testnet=false`, stopped canary bot, risk limits |
| Running image | `sha-<commit>` and the running image ID |

## 4. Enable the gate (named decision)

Only the named escalation owner may authorize this step. Record the decision in
the evidence bundle with the operator, UTC timestamp, testnet evidence location,
baseline cleanup record, production bootstrap evidence, the authoritative preflight record,
canary cap, and the reason live trading is being enabled.

1. Confirm the authoritative preflight on the populated production baseline
   passed and the testnet evidence is complete.
2. Edit the NAS `.env` once:

   ```dotenv
   TRADING_LIVE_ENABLED=true
   TRADING_EXCHANGE_SANDBOX=false
   ```

3. Recreate the gate-reading services together so no service keeps an old value:

   ```sh
   cd /share/Docker/trading-bot
   docker compose -f docker-compose.prod.yml up -d --force-recreate \
       app engine horizon scheduler nginx
   ```

4. Verify the production boundary before running the final preflight:

   ```sh
   # Compose must show gate true, sandbox false, production market data, and the
   # canary image tag (never latest).
   docker compose -f docker-compose.prod.yml config | \
       grep -E 'image:|TRADING_LIVE_ENABLED|TRADING_EXCHANGE_SANDBOX|ENGINE_MARKET_DATA'

   # Application gate must print true.
   docker compose -f docker-compose.prod.yml exec app \
       php artisan tinker --execute="echo config('trading.live_enabled') ? 'true' : 'false';"

   # Application sandbox must print false.
   docker compose -f docker-compose.prod.yml exec app \
       php artisan tinker --execute="echo config('trading.exchange.sandbox') ? 'true' : 'false';"

   # Engine startup log must show exchange_sandbox=false.
   docker compose -f docker-compose.prod.yml logs engine | \
       grep exchange_sandbox | tail -1

   # The canary credential must not be testnet.
   docker compose -f docker-compose.prod.yml exec app \
       php artisan tinker --execute="echo App\Models\ExchangeCredential::where('id', <canary-credential-id>)->value('testnet') ? 'true' : 'false';"

   # Heartbeat must show live_trading true. The shell does not source .env.
   APP_PORT=$(sed -n 's/^APP_PORT=//p' .env)
   APP_PORT=${APP_PORT:-8000}
   curl -fsS "http://127.0.0.1:${APP_PORT}/health/engine"
   ```

   The heartbeat has no sandbox field; do not use it to prove the sandbox. The
   application config, engine startup log, and production endpoints
   `wss://stream.binance.com:9443/ws` and `https://api.binance.com` are the
   sandbox evidence. The `image:` line must show the same
   `sha-<commit>` recorded in the baseline cleanup record; a `latest` image blocks
   enablement.

Never edit `docker-compose.prod.yml` to enable live trading. The gate lives in
`.env` so the app, engine, Horizon, and scheduler all read one value.

## 5. Default `php artisan live:preflight`

With the gate enabled, run the final blocking check:

```sh
cd /share/Docker/trading-bot
docker compose -f docker-compose.prod.yml exec app php artisan live:preflight
```

Default mode requires the application gate and the engine heartbeat to be
enabled and equal. Any other failure also exits non-zero with remediation. This
is the last gate before real money.

If the final default `live:preflight` fails after you enable the gate, set
`TRADING_LIVE_ENABLED=false` immediately and stop. Recreate the gate-reading
services, confirm the app and heartbeat are false, and preserve the failed
output for review. Do not start the canary with a failing check.

## 6. Canary

The canary is one live bot with a small allocation. No other live bot may run
while it is active.

### Start the canary

Start the pre-created canary bot with the exact `<bot name> on Binance`
confirmation. Confirm the engine is running, the heartbeat is fresh, and the bot
is the only live bot on its credential.

### Numeric cap

Allocate the lesser of 1% of account equity and a USD 250 absolute cap. Compute
the cap at canary start from the exchange account's USDT valuation and record
the equity, the computed cap, and the bot's capital allocation:

```text
canary_cap = min(0.01 * account_equity_usdt, 250 USDT)
bot_capital_allocation <= canary_cap
```

The cap is denominated in `USDT` because it comes from the account valuation.
The canary bot's own capital allocation, inventory, fees, P&L, and risk limits
remain in that bot's quote asset; the system does not convert the bot's units to
USDT for display or accounting. If equity is unknown or the computed cap is
below the exchange minimum order notional, do not start the canary.

### Observation window

Observe the canary for at least 60 minutes from the first live fill and at least
20 completed ticks, whichever finishes later. Do not add bots, raise the
allocation, or change strategy parameters during the window. If no fill occurs
within 60 minutes, extend once to 120 minutes and then stop the bot.

### Numeric abort threshold

Abort immediately and follow [Rollback](#rollback) if any of the following is
true:

- cumulative realized loss reaches the lesser of 0.5% of account equity and 25%
  of the canary allocation;
- two consecutive ticks fail;
- any order or inventory reconciliation mismatch appears;
- the engine heartbeat is stale for more than 60 seconds;
- a safety pause, alert-delivery failure, or kill switch occurs.

The threshold is a ceiling, not a target. The operator may abort earlier for any
safety concern.

### Canary success

The canary passes only when the full window completes with no abort condition,
every exchange order matches a local record, open orders are zero or expected,
and the recorded P&L and inventory match the exchange. Stop the bot at the end
of the window and keep the gate decision and evidence with the release record.

## Kill switch

The kill switch is the first action for any live incident. It writes
`desired_status=paused` for every non-stopped bot, publishes `kill_switch`, and
cancels open live orders locally when the engine heartbeat is expired or the
command cannot be published.

1. Activate the kill switch in the dashboard (or have the named owner do it).
2. Confirm every bot shows paused or stopped.
3. Confirm the exchange has no open orders for the affected symbols.
4. Confirm base and quote balances are unchanged; the kill switch must not sell
   inventory.
5. If the dashboard is unreachable, stop the engine container to halt new
   placements, then cancel resting orders in the exchange UI. Never place a
   market order as an emergency substitute.
6. If inventory remains and the incident is contained, use
   [Manual flatten](#manual-flatten).

Record the activation time, affected bots, order IDs canceled, balances before
and after, and whether the local fallback path ran.

## Manual flatten

Manual flatten is the only way to liquidate live inventory after a safety pause.
It is a deliberate operator action, never automatic and never a market order.

Preconditions: the kill switch has run, the bot is paused or stopped, the engine
is not placing orders, and the operator has exchange access.

### Order type

Use a **Spot limit order with IOC time-in-force**. Never use a market order, a
stop order, or an OCO as a flatten shortcut. For spot inventory, flatten means
selling the remaining base asset for quote; quote inventory is already the
flattened side.

### Quantity source

Take the quantity from the **exchange free balance** for the base asset: the
`free` field returned by the private account endpoint (or the equivalent Spot
wallet display). Do not use `locked` balance, the local ledger, or the bot's
recorded inventory. Locked quantity belongs to open orders and becomes available
only after they cancel. Round the quantity down to the symbol's `LOT_SIZE`
step; if the remainder is below `MIN_NOTIONAL`, leave the dust and record it.

### Price and protection rule

Capture the best bid at flatten start as the reference price. Place the sell at
the current best bid. If it does not fill, reprice no lower than 0.5% below the
reference price. Attempt at most three times; if still unfilled, stop and
escalate rather than chasing the price down. The protection rule prevents a
manual action from becoming a market-like liquidation during a thin book.

### Verification

After each order:

1. Confirm the exchange reports the order filled or canceled, with the expected
   quantity and price.
2. Confirm exchange open orders for the symbol are zero.
3. Confirm the base free balance is zero or only dust below `MIN_NOTIONAL`.
4. Confirm the dashboard has no open local orders for the bot.
5. Confirm the engine log stops emitting placements and fills for the bot.

### Evidence

Record the symbol, order type and time-in-force, quantity source, quantity, each
limit price and protection bound, exchange order IDs, fill prices, before and
after free balances, timestamps, and a screenshot or JSON export of the final
balances and zero open orders. Attach the engine log slice for the flatten
window.

## Restart with resting orders

The engine reconciles durable local orders with the exchange after a restart. Do
not assume a restart is safe just because the process is healthy.

1. Before restarting, export the exchange's open orders for every live symbol.
2. Restart the engine (or the host) and wait for a fresh heartbeat.
3. Compare every exchange order's client order ID with an open or partially
   filled local `orders` row.
4. Read the engine reconciliation log for the restart window.
5. **Cancel only orders with no matching local record.** Cancel them through the
   exchange, record their IDs, and recheck. Never cancel a matched order merely
   because it is resting; the engine owns it.
6. Treat the bot as healthy only after every resting order is reconciled, every
   orphan is canceled, and the local and exchange views agree.

If reconciliation reports a conflict, leave the bot paused, preserve the logs,
and escalate. Do not restart it again in a loop.

## Rollback

Rollback is mandatory after an abort threshold, a failed final preflight, a
reconciliation conflict, or an operator decision to stop real-money trading.
Perform the steps in this order.

1. Activate the [kill switch](#kill-switch) and confirm all bots pause.
2. Set the gate false in the NAS `.env`:

   ```dotenv
   TRADING_LIVE_ENABLED=false
   ```

3. Recreate the gate-reading services:

   ```sh
   cd /share/Docker/trading-bot
   docker compose -f docker-compose.prod.yml up -d --force-recreate \
       app engine horizon scheduler nginx
   ```

4. Verify both sides are closed. The application must print `false` and the
   heartbeat must contain `"live_trading":false`:

   ```sh
   docker compose -f docker-compose.prod.yml exec app \
       php artisan tinker --execute="echo config('trading.live_enabled') ? 'true' : 'false';"
   APP_PORT=$(sed -n 's/^APP_PORT=//p' .env)
   APP_PORT=${APP_PORT:-8000}
   curl -fsS "http://127.0.0.1:${APP_PORT}/health/engine"
   ```

5. If the failure is code-related, deploy the previous known-good tag:
   `sudo ./deploy.sh --rollback`. The gate stays false across the image
   rollback.
6. Persist the rollback tag into the NAS `.env`, because direct Compose commands
   read `IMAGE_TAG` from the file and `deploy.sh` does not export it to your
   shell:

   ```sh
   IMAGE_TAG=$(sudo cat .desired-tag)
   if grep -q '^IMAGE_TAG=' .env; then
       sed -i "s|^IMAGE_TAG=.*|IMAGE_TAG=${IMAGE_TAG}|" .env
   else
       printf '\nIMAGE_TAG=%s\n' "${IMAGE_TAG}" >> .env
   fi
   docker compose -f docker-compose.prod.yml config | grep 'image:'
   ```

   The output must show the rollback tag, never `latest` or the failed canary
   tag. After `sudo ./deploy.sh --use-latest`, do the same with
   `IMAGE_TAG=latest`.
7. Cancel any resting orders with no matching local record, following
   [Restart with resting orders](#restart-with-resting-orders).
8. Manually flatten remaining live inventory with
   [Manual flatten](#manual-flatten).
9. Preserve the evidence listed under [Escalation](#escalation). Do not delete
   logs, prune the failed image, or edit database rows.

Do not re-enable the gate until a new named decision records fresh testnet
evidence, a completed baseline cleanup record, a production bootstrap, and a
new canary plan.

## Escalation

The named escalation owner is the repository owner, GitHub `@johnson407`. Contact
that owner for any abort, kill-switch activation, reconciliation mismatch, stale
engine heartbeat longer than 60 seconds, failed alert delivery, or unexpected
live P&L. The owner decides whether to continue, roll back, or flatten.

### Evidence to preserve

Preserve the following before changing containers or cleaning up:

- the full `live:preflight --pre-enable` and final `live:preflight` output;
- the testnet evidence, the baseline cleanup record, and the production bootstrap
  evidence;
- the signed go-live decision;
- `deploy.log`, `.last-good`, and the running image tag;
- engine logs covering ticks, placements, fills, reconciliation, and errors;
- exchange order and fill exports, including client order IDs;
- before/after free balances and screenshots;
- kill-switch and activity-log timestamps;
- a short incident timeline with UTC times and the operator's actions.

Keep the artifacts with the release record. A rollback or abort without evidence
is treated as an unresolved incident.
