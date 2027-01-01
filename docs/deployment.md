# Production Deployment on a QNAP NAS

This runbook describes the outbound-only production deployment for the trading
bot. GitHub Actions tests every pull request and every push to `main`. A green
`main` build publishes three private GHCR images. A scheduled task on the NAS
pulls the desired image and activates it, waiting for all seven services to become
healthy.

The architecture, trade-offs, and failure-handling decisions are recorded in
[the QNAP CI/CD design](superpowers/specs/2026-11-22-qnap-ci-deploy-design.md).
The OpenSpec change is `add-qnap-ci-deploy`.

## What runs where

- **GitHub Actions** runs the PHP test suite. `main` builds publish
  `ghcr.io/johnson407/trading-bot`,
  `ghcr.io/johnson407/trading-bot-nginx`, and
  `ghcr.io/johnson407/trading-bot-engine`, tagged with `sha-<commit>` and
  `latest`.
- **GHCR** stores all three private images. The NAS needs only `read:packages`.
- **QNAP NAS** runs the seven containers from `docker-compose.prod.yml`. It polls
  outbound on a five-minute cron and never accepts an inbound deployment
  connection.

The production images contain the application code, Composer production
dependencies, and compiled frontend assets. The NAS does not need the repository,
PHP, Composer, or Node.js.

## Preflight

Run these on the NAS over SSH before the first install. The account is
`johnson-admin`, and the generated key `~/.ssh/id_ed25519_qnap` is authorized.

```sh
export PATH="/share/CACHEDEV2_DATA/.qpkg/container-station/bin:$PATH"
uname -m
id
docker version
docker compose version
docker-compose version
ls -ld /share/Docker
df -h /share/Docker
ls -l /etc/config/crontab
crontab -l
```

Recorded on 2026-11-22:

| Item | Value |
| --- | --- |
| SSH host / account | `192.168.88.150` / `johnson-admin`; ED25519 host key `SHA256:L8xAi87zl8yZN3t3PLsFNM7/nl8ti/I6uy1LT0Poryo` |
| NAS / OS | QNAP `TS-X53II`, QTS `5.2.11` (build `20261114`) |
| Architecture | `x86_64`; CI images are `linux/amd64` |
| Docker Engine | `27.1.2-qnap8`; binary at `/share/CACHEDEV2_DATA/.qpkg/container-station/bin/docker`, not on the default non-interactive PATH |
| Docker Compose | `v2.29.1-qnap2` |
| Container share | `/share/Docker` → `/share/CACHEDEV2_DATA/Docker`; `/share/Container` does not exist |
| Free space | 1.3 TB available on `/share/CACHEDEV2_DATA` (79% used) |
| Cron state | Installed 2026-11-22 in `/etc/config/crontab`; first scheduled poll at 18:55 logged `desired image latest is already running and healthy`. QTS reads `/tmp/cron/crontabs/admin`, which must match the source file. |

Port `8000` is free; port `443` is already used by QTS. The Docker socket is
`/var/run/docker.sock`, owned by `admin:administrators`; `johnson-admin` is in
`administrators` and can run Docker when the Container Station directory is on
`PATH`. If `docker compose version` is unavailable, the deploy script falls back
to `docker-compose`. The architecture must be `amd64`; the CI images are built
for `linux/amd64`.

Budget about 3 GiB of memory for the Compose limits (roughly 2.7 GiB of
service limits plus host headroom) and at least 1 GiB of free disk beyond the
images, database, and Redis data. The service defaults are 512 MiB each for
`app`, `engine`, `horizon`, and `postgres`, 256 MiB each for `scheduler` and
`redis`, and 128 MiB for `nginx`; override them with the `*_MEM_LIMIT`
variables in `.env` when the host has more or less capacity. Docker log rotation
bounds each service near 30 MiB, so keep several GiB free for images and data.
Check `df -h /share/Docker` and `docker stats` after the first deployment.

### Upgrading an existing deployment

Production Compose requires `ENGINE_INTERNAL_TOKEN`. Before deploying a
`latest` image to an existing NAS whose `.env` predates the token, add it and
keep the file at mode `600`:

```sh
printf 'ENGINE_INTERNAL_TOKEN=%s\n' "$(openssl rand -hex 32)" >> .env
chmod 600 .env
```

The `app` and `engine` services read the same value. `deploy.sh` validates that
the token is present in `.env` or the environment and runs the Compose config
check before pulling images. A missing token or invalid configuration aborts
that poll without changing containers or recording a hold, so a bad deployment
cannot become a held image. Verify the NAS configuration first:

```sh
docker compose -f docker-compose.prod.yml config --quiet
```

Then run the normal poll or deployment command. Rotate by replacing the value
and recreating both services together.

The default `TRADING_TICK_INTERVAL` is 10 seconds. If the NAS `.env` pins
`TRADING_TICK_INTERVAL=60`, that value overrides the new default for newly
created bots and for the engine's quote-staleness bound. Set it to `10` and
recreate `app` and `engine`. The forward migration lowers existing bots stored
at exactly 60 seconds to 10; any other explicit interval is left unchanged.

Releases that add running-paper reconcile require a two-phase rollout:

1. Run the forward migration from the current app container:
   `docker compose exec app php artisan migrate --force`. This adds
   `bots.reconcile_pending`; the old app and engine ignore it.
2. Deploy the engine image that understands `reconcile`.
3. Deploy the app image that publishes reconcile commands.

Deploy the app and engine images together for bot-creation changes. The
post-round duplicate-level rejection runs in the engine, so an app-only deploy
leaves that guard disabled while the form and preview have already changed.

Do not deploy the new app before the engine: an old engine would reset strategy
state without cancelling open orders. The new engine also requires the column,
so the migration must run before the engine image starts.

Roll back in reverse: app first, then clear pending reconcile requests, then
engine. The old engine ignores `reconcile_pending`, but clearing prevents a
later upgrade from acting on a stale request. Do not clear
`cancel_retry_requested`; it is used by other cancellation retries.

```sql
UPDATE bots
   SET reconcile_pending = false
 WHERE reconcile_pending = true;
```

Releases that add `grid_levels.operator_canceled_at` (the operator-cancel
disarm marker) require a three-step sequence:

1. Run the migration from a one-off new application container while the old app
   and engine continue serving.
2. Deploy the new engine image.
3. Deploy the new application image that publishes engine-owned live cancels.

Do not put the new app into service before the new engine: during that window
the old engine would cancel a live order at the venue, ignore the operator
marker, and allow the next tick to replace it. Keep live bots stopped or the
live gate closed during the window. On rollback, deploy the previous application
image first (restoring the direct cancel), then the previous engine. The
previous engine ignores the marker and may re-place at an operator-canceled level
on its next tick; keep affected bots stopped or kill-switched until the forward
image is redeployed, then rebuild or reset the grid (paper bots may reconcile)
before resuming.

Releases that change live disarm bookkeeping need no database migration or
manual grid reset. Deploy the engine normally; on the first live tick after
restart, the engine normalizes legacy venue-rounded `disarmed_levels` keys and
paired prices to the active grid's plan prices using the cached symbol rules
before applying pending fills, pruning disarmed levels, or evaluating the
strategy. The normalized state is persisted once. If symbol rules or active grid
levels are unavailable, normalization is skipped for that tick without failing
trading. Rolling back to the previous engine is compatible with normalized
plan-price keys; the old engine may write venue-rounded keys again, which a
later forward deploy normalizes.

## Live-trading preflight

Live trading is disabled by default. The production gate, the pre-deploy rule,
the read-only preflight, the pre-live drill phase, in-place baseline cleanup, and the separate post-deploy enablement procedure are below. The complete go-live,
canary, kill-switch, manual-flatten, restart-with-resting-orders, rollback, and
escalation procedure is the [live-trading runbook](live-trading.md); complete it
before enabling real money.

### One live-gate source

`TRADING_LIVE_ENABLED` in the NAS `.env` is the only production gate. The
application reads it as `config('trading.live_enabled')`, and the engine reads
the same value and reports it in the heartbeat as `live_trading`.
`docker-compose.prod.yml` passes `${TRADING_LIVE_ENABLED:-false}` to the engine,
and the app, engine, Horizon, and scheduler share the same `.env`, so no service
can see a different value.

During the documented pre-live drill phase, that same NAS `.env` is the only drill gate source and is true for the phase only. In-place cleanup returns it to false for the production baseline. There is no second gate, no per-service
override, and no Compose edit. Never hardcode the gate in Compose.

### Pre-deploy rule

Except during the documented pre-live drill phase, production must be false
during every deployment:

1. Before pulling or activating an image, confirm
   `grep '^TRADING_LIVE_ENABLED=' .env` reports `TRADING_LIVE_ENABLED=false` (or
   the key is absent, which also defaults to false). Record the value. A true
   value is allowed only while the stack is the pre-live testnet drill environment; it must return to false at in-place cleanup.
2. Deploy with the gate false, including parity, credential-policy, preflight,
   and runbook changes.
3. After the stack is healthy, confirm the application config and the engine
   heartbeat report the same value:
   `php artisan tinker --execute="echo config('trading.live_enabled') ? 'true' : 'false';"`
   and `GET /health/engine` (`"live_trading":false` for the production
   baseline).

Enabling live trading is a separate action, never part of a deployment.

### Pre-enablement mode

After deployment and before any gate change, run:

```sh
docker compose -f docker-compose.prod.yml exec app \
    php artisan live:preflight --pre-enable
```

`--pre-enable` expects the closed gate. It treats a false application gate and a
matching false engine heartbeat as expected and still blocks on every other
check. It exits non-zero and names the failing check and remediation. Resolve
every non-gate blocker, then complete the testnet evidence in the runbook.

Run this mode twice: once on the pre-drill baseline, and again after in-place cleanup, when the production identity, real credential, canary bot, and risk limits exist or are preserved.
The second run is the authoritative one because it sees the populated production
baseline.

### Pre-live drill phase and in-place cleanup

The existing NAS stack may serve as the testnet drill environment only while it
holds no real-money exchange credentials, no real exchange account, and no
real-money portfolio. Paper bots and the operator login do not count. If a real
credential, account, or portfolio exists, use a dedicated non-production stack
instead.

During the drill phase:

- run the exact canary image tag, not `latest`;
- suspend the automatic five-minute `deploy.sh` poll and clear `.hold` before
  changing the gate, so a poll cannot redeploy, restart, or roll back the stack
  mid-drill;
- use testnet-only credentials with `testnet = true`;
- set `TRADING_LIVE_ENABLED=true` and `TRADING_EXCHANGE_SANDBOX=true`;
- keep `IMAGE_TAG=sha-<commit>` in the same `.env` because direct
  `docker compose` commands do not inherit `deploy.sh`'s exported tag and
  otherwise fall back to `latest`;
- keep the NAS `.env` at mode `600`, owned by the SSH operator `johnson-admin`;
  the QTS `admin` poll must also be able to read it (root or an ACL);
- point public market data at Binance testnet; and
- complete all 11 drills and their evidence in the runbook.

The drill phase ends with **in-place cleanup**; a destructive volume reset is
not required. Preserve the production database, `APP_KEY`, production owner
account, real credentials, and risk limits.

- If drills ran on a dedicated non-production stack, tear down only that
  dedicated stack (`down -v` from its own directory) after copying evidence;
  leave the production stack, its `.env`, and its volumes untouched.
- If drills ran on the shared NAS stack, return it in place: stop drill bots,
  cancel pending/open/partially-filled orders, flatten remaining inventory or
  record dust below `MIN_NOTIONAL`, revoke/delete drill bots/users and testnet
  credentials, and edit `.env` to restore production market-data endpoints,
  `APP_ENV=production`, production `APP_URL`, `TRADING_LIVE_ENABLED=false`, and
  `TRADING_EXCHANGE_SANDBOX=false`. Keep existing database values, Redis values,
  engine internal token, and `APP_KEY`; keep `IMAGE_TAG=sha-<commit>`. Rotate
  `APP_KEY` only when intentionally resetting the account database, never as a
  routine cleanup step. Set the NAS `.env` to mode `600`, owned by the SSH
  operator `johnson-admin` (the QTS `admin` poll must also be able to read it,
  as root or through an ACL), and recreate `app engine horizon scheduler nginx`.
  Email delivery is optional when the managed alert watcher is the alert channel.
- Verify the production baseline with
  `docker compose -f docker-compose.prod.yml config`. For a brand-new baseline,
  verify all counts are zero. For a preserved production baseline, record the
  actual counts and confirm zero running/paused bots, zero open local and
  exchange orders, zero testnet credentials, expected real credentials
  preserved, and inventory reconciled or flattened to dust below
  `MIN_NOTIONAL`. Do not delete production data to force counts to zero.
- Confirm or register the production owner account, confirm or add the real
  credential with `testnet = false`, confirm or set risk limits, and confirm or
  create the stopped canary bot in live mode. Do not start the bot. Run the
  authoritative `live:preflight --pre-enable` on that populated baseline.
  Re-enable the automatic deploy poll only after the baseline is verified.

### Default mode and post-deploy enablement

When the authoritative preflight passes and the named operator records the
go-live decision, enable the gate by setting both values once in `.env`:

```dotenv
TRADING_LIVE_ENABLED=true
TRADING_EXCHANGE_SANDBOX=false
```

Recreate `app`, `engine`, `horizon`, `scheduler`, and `nginx` (nginx caches the
app container IP), then verify the production boundary before the final check:

- Compose shows the canary `sha-<commit>` image tag, never `latest`, gate true,
  sandbox false, and production market-data endpoints.
- The application config prints gate true and sandbox false.
- The engine startup log shows `exchange_sandbox=false`.
- The canary credential has `testnet = false`.

Then run the final check:

```sh
docker compose -f docker-compose.prod.yml exec app php artisan live:preflight
```

Default mode requires both the application gate and the engine heartbeat to be
enabled and equal; it exits non-zero on a closed or mismatched gate or any other
blocker. It does not inspect the sandbox, so the checks above are required. If
this final preflight fails, set `TRADING_LIVE_ENABLED=false` immediately and stop.
Only after it passes may the operator start the canary.

Both modes are read-only. They never change a bot, order, credential, or
kill-switch row. Their output links to [docs/live-trading.md](live-trading.md).

### Required checks

| Check | Both modes |
| --- | --- |
| Application live gate | False for `--pre-enable`; true for default mode |
| Engine heartbeat freshness | Present and no older than the 10-second TTL |
| Engine live flag | Matches the mode's expected value |
| App/engine gate match | Heartbeat `live_trading` equals `config('trading.live_enabled')` |
| Transport security | `APP_URL` uses HTTPS outside local/testing, or a private/loopback LAN address not exposed publicly |
| Horizon | `horizon:status` reports running |
| Scheduler heartbeat | Present and no older than the three-minute grace |
| Conflicting live credentials | No credential, and no user/exchange/effective-testnet slot, has more than one active live bot |

### Deploying the credential migration

The app entrypoint applies the migration that adds `exchange_credentials.revoked_at`.
The engine waits up to 60 seconds for that column at startup and exits with a
pending-migration error if it never appears. Deploy the migration and the new
engine image before using revocation in the UI; an old engine would not filter
revoked credentials.

### Production controls before live

These deployment controls are required by the preflight and the
[live-trading runbook](live-trading.md); their evidence is recorded with the
go-live decision.

- For any publicly reachable deployment, terminate TLS in front of the published
  Nginx port, redirect HTTP to HTTPS, and send HSTS
  (`Strict-Transport-Security: max-age=31536000; includeSubDomains`). Set
  `APP_URL` to the public `https://` URL. A private-LAN deployment may use plain
  HTTP when `APP_URL` is a private or loopback address and the port is not
  exposed publicly; the preflight accepts that case.
- Run the managed alert watcher from `/share/Docker/trading-bot/alert-watch.sh`
  once per minute. It reads the application log from a durable byte offset,
  appends critical `AlertMail` output to `/share/Docker/trading-bot-alerts.log`,
  catches up after reboots and container replacements, and exposes
  `sudo ./alert-watch.sh --check`. `MAIL_MAILER=log` is acceptable when that
  watcher is the alert channel; SMTP is optional.
- Create exchange keys for spot trading only, with withdrawals disabled.
- Add an exchange-side IP allowlist for the NAS egress address.
- Keep the NAS `.env` at mode `600`; mode `644` is only for the local Docker
  Compose bind mount, never the NAS.

The [security checklist](security.md#transport-and-deployment) records the same
controls.

## NAS layout

Keep configuration, state, and logs together in a persistent directory. The
examples use `/share/Docker/trading-bot`:

```text
/share/Docker/trading-bot/
├── docker-compose.prod.yml   # reference copy of the repository file
├── deploy.sh                 # outbound deploy script
├── alert-watch.sh            # once-per-minute alert catch-up watcher
├── .env                      # secrets and runtime configuration, mode 600
├── .docker/                  # registry credential, mode 700/600
├── .desired-tag              # optional pin; absent means latest
├── .last-good                # last fully healthy tag and image IDs
├── .hold                     # failed image ID to skip
├── .alert-watch-state        # watcher log inode and byte offset
├── .alert-watch-heartbeat    # last successful watcher run, epoch seconds
├── .alert-watch.lock/        # watcher single-instance lock
└── deploy.log                # deployment log, capped near 1 MB
```

The scripts resolve their state relative to their own directory and do not need
the repository. The alerts output log stays at
`/share/Docker/trading-bot-alerts.log` and keeps its existing lines; the watcher
only appends new `ALERT_MAIL Subject: ...` lines to it. The old manual
`/share/Docker/trading-bot-alert-watch.sh` loop is retired. The compose file is
the reference version from the repository; update the NAS copy manually when
infrastructure changes. Compose project volumes are named `app-storage`,
`postgres-data`, and `redis-data` inside the project namespace (for example,
`trading-bot_app-storage`).

The compose stack publishes only the Nginx port (`APP_PORT`, default `8000`).
PostgreSQL and Redis are internal. Application storage is shared read-only with
Nginx so public uploads work.

## First installation

1. Create the directory and copy the runtime files. In each NAS shell, put
   Container Station's Docker binary on `PATH` first:

   ```sh
   export PATH="/share/CACHEDEV2_DATA/.qpkg/container-station/bin:$PATH"
   ssh johnson-admin@192.168.88.150 'mkdir -p /share/Docker/trading-bot'
   scp docker-compose.prod.yml deploy/qnap/deploy.sh deploy/qnap/alert-watch.sh \
       johnson-admin@192.168.88.150:/share/Docker/trading-bot/
   ssh johnson-admin@192.168.88.150 \
       'chmod 755 /share/Docker/trading-bot/deploy.sh /share/Docker/trading-bot/alert-watch.sh'
   ```

2. Create `.env` on the NAS. Never commit it or bake it into an image. Start from
   `.env.example` and set at least:

   ```dotenv
   APP_NAME="Grid Trading Bot"
   APP_ENV=production
   APP_KEY=base64:<32 random bytes>
   APP_DEBUG=false
   APP_URL=http://192.168.88.150:8000
   APP_PORT=8000

   DB_CONNECTION=pgsql
   DB_HOST=postgres
   DB_PORT=5432
   DB_DATABASE=trading_bot
   DB_USERNAME=trading_bot
   DB_PASSWORD=<strong password>

   REDIS_HOST=redis
   REDIS_PORT=6379
   QUEUE_CONNECTION=redis
   CACHE_STORE=redis
   SESSION_DRIVER=database

   TRADING_LIVE_ENABLED=false   # keep false until the named go-live decision

   ENGINE_INTERNAL_TOKEN=<openssl rand -hex 32>
   ```

   Use the same `ENGINE_INTERNAL_TOKEN` value for the `app` and `engine`
   services. In production the app and engine refuse to start when the listener
   is reachable beyond loopback and the token is empty. To rotate it, replace
   the value in `.env` and restart both services together; Laravel sends it as
   `Authorization: Bearer <token>` on plan requests.

   Generate a key locally with `php artisan key:generate --show`, or with:

   ```sh
   printf 'base64:%s\n' "$(openssl rand -base64 32)"
   ```

   Prototype the database with the same `DB_DATABASE`, `DB_USERNAME`, and
   `DB_PASSWORD` values; the `postgres` service creates them on first start.
   Keep `APP_KEY` stable. Exchange credentials are encrypted with it, so changing
   the key makes existing credentials unreadable.

   ```sh
   chmod 600 /share/Docker/trading-bot/.env
   ```

3. Log in to GHCR with a GitHub **personal access token (classic)** that has only
   `read:packages`. Fine-grained tokens do not support GitHub Packages/GHCR. Do
   not reuse a write-capable CI token. Store the credential beside the deployment
   files so the scheduled task works regardless of which account runs it:

   ```sh
   mkdir -p /share/Docker/trading-bot/.docker
   chmod 700 /share/Docker/trading-bot/.docker
   printf '%s' '<read-only-token>' | \
       DOCKER_CONFIG=/share/Docker/trading-bot/.docker \
       docker login ghcr.io -u johnson407 --password-stdin
   chmod 600 /share/Docker/trading-bot/.docker/config.json
   ```

   If the registry rejects `johnson407`, retry with `x-access-token` as the
   username. `deploy.sh` automatically uses `.docker/config.json` when it exists.
   Rotate the credential by logging in again with a new token and revoking the
   old one.

4. Validate the stack definition and the script:

   ```sh
   cd /share/Docker/trading-bot
   docker compose -f docker-compose.prod.yml config
   DRY_RUN=1 ./deploy.sh
   ```

   A dry run prints the pull, activation, and health-wait commands and changes no
   state. It does not pull images.

5. Perform the first real deployment:

   ```sh
   ./deploy.sh
   ```

   The first poll deploys `latest`. The script pulls all three images, starts the
   stack, and waits up to 180 seconds for `app`, `nginx`, `horizon`, `scheduler`,
   `postgres`, and `redis` to report healthy. On success it records `.last-good`
   and removes `.hold`.

6. Verify the stack:

   ```sh
   docker compose -f docker-compose.prod.yml ps
   curl -fsS http://127.0.0.1:8000/up
   curl -fsS http://127.0.0.1:8000/login > /dev/null
   docker compose -f docker-compose.prod.yml logs --tail=100 app horizon scheduler
   ```

   First deployment recorded on 2026-11-22: image
   `sha-b4239202475ad86b94b8580663fb750980088c27`, all seven services healthy,
   `/up` and `/login` returned HTTP 200, `app_env=production`, live trading
   disabled, and the database contained zero users before bootstrap. The UI is
   available at `http://192.168.88.150:8000`.

   End-to-end update verified on 2026-11-22: the green `main` commit
   `81a91d7da1be02e162013715502073d598c8cb84` was published, the `19:15` cron
   poll activated `sha-81a91d7da1be02e162013715502073d598c8cb84` at `19:16:44`
   (within one five-minute interval), all seven services were healthy, and `/up`
   returned `Application up`. The `19:05` and `19:10` polls correctly skipped
   because the running image had not changed.

7. Create the first account. The production database starts empty; no development
   rows or exchange credentials are copied. Open `/register`, create the account,
   and verify the email. Mail uses the `log` driver by default, so the verification
   link is in `storage/logs/laravel.log` inside the `app` container:

   ```sh
   docker compose -f docker-compose.prod.yml exec app \
       tail -n 50 storage/logs/laravel.log
   ```

   The `log` mailer is acceptable while live trading is enabled when the managed
   alert watcher reads the application log and alerts the operator on critical
   `AlertMail` output. SMTP is optional. Keep the watcher scheduled and
   `sudo ./alert-watch.sh --check` passing before the gate is enabled.

   Alternatively, create a verified account explicitly:

   ```sh
   docker compose -f docker-compose.prod.yml exec app \
       php artisan tinker --execute="\App\Models\User::factory()->create(['name'=>'Owner','email'=>'owner@example.com','password'=>'change-me-now']);"
   ```

8. Install the five-minute poll. On QTS, add this line to `/etc/config/crontab`
   and restart cron. `johnson-admin` cannot write that file, so use a
   sudo-capable account or the QTS Task Scheduler running as `admin`:

   ```cron
   */5 * * * * cd /share/Docker/trading-bot && ./deploy.sh >/dev/null 2>&1
   ```

   ```sh
   sudo sh -c 'echo "*/5 * * * * cd /share/Docker/trading-bot && ./deploy.sh >/dev/null 2>&1" >> /etc/config/crontab'
   sudo /etc/init.d/crond.sh restart
   grep trading-bot /etc/config/crontab
   ```

   On the tested NAS, restarting cron did not refresh the active spool. Confirm
   `/tmp/cron/crontabs/admin` matches `/etc/config/crontab`; if it does not, sync
   it and restart again:

   ```sh
   sudo cp /etc/config/crontab /tmp/cron/crontabs/admin
   sudo chown 0:0 /tmp/cron/crontabs/admin
   sudo chmod 600 /tmp/cron/crontabs/admin
   sudo /etc/init.d/crond.sh restart
   ```

   The first scheduled poll on 2026-11-22 ran at 18:55 and logged
   `desired image latest is already running and healthy; nothing to do`. The
   command also works from an account with Docker access because the script
   discovers Container Station's Docker binary and reads
   `.docker/config.json` beside itself. The script writes `deploy.log` itself, so
   cron does not redirect into the same file. If the installed QTS does not
   persist `/etc/config/crontab`, use the QTS scheduled-task UI or an
   `autorun.sh` entry with the same command. Confirm the entry survives a reboot.

9. Install the alert watcher. It reads `storage/logs/laravel.log` through
   `docker compose -f docker-compose.prod.yml exec -T app`, so the `app`
   container must be healthy first. Stop any old manual watcher before enabling
   the scheduled one:

   ```sh
   ps w | grep '[t]rading-bot-alert-watch.sh'
   # Stop any PID shown above, then confirm no output remains:
   # kill <pid>
   ```

   Baseline the new watcher against the current log end, then confirm the state
   file and heartbeat exist and the existing alerts log was not rewritten:

   ```sh
   cd /share/Docker/trading-bot
   sudo ./alert-watch.sh
   test -s .alert-watch-state
   test -s .alert-watch-heartbeat
   tail -n 5 /share/Docker/trading-bot-alerts.log
   ```

   Add the once-per-minute catch-up to `/etc/config/crontab` and sync the active
   spool the same way as the five-minute deploy poll:

   ```cron
   * * * * * cd /share/Docker/trading-bot && ./alert-watch.sh >/dev/null 2>&1
   ```

   ```sh
   sudo sh -c 'echo "* * * * * cd /share/Docker/trading-bot && ./alert-watch.sh >/dev/null 2>&1" >> /etc/config/crontab'
   sudo cp /etc/config/crontab /tmp/cron/crontabs/admin
   sudo chown 0:0 /tmp/cron/crontabs/admin
   sudo chmod 600 /tmp/cron/crontabs/admin
   sudo /etc/init.d/crond.sh restart
   grep alert-watch /etc/config/crontab
   grep alert-watch /tmp/cron/crontabs/admin
   ```

   Wait one minute, then verify the scheduled run passes the health check:

   ```sh
   sleep 60
   sudo ./alert-watch.sh --check
   ```

   The watcher reads from a durable byte offset, so a failed `exec` or an `app`
   container replacement during a deploy leaves the position unchanged and the
   next run catches up. It holds a single-instance lock and baselines only on the
   first successful run; if the baseline fails, no state is written, so retry
   it before adding the cron entry.

## Routine operation

Push a tested commit to `main`. The `tests` job must pass, then
`build-and-push` publishes all three images. Within one polling interval the NAS
pulls the new desired image, activates it, and records it as last-good.

Watch a deployment:

```sh
cd /share/Docker/trading-bot
tail -f deploy.log
docker compose -f docker-compose.prod.yml ps
```

The deploy script takes a single-instance lock. If a poll arrives while a deploy
is running, it exits without changing anything. When the desired registry image
already matches the running application and all seven services are healthy, the
poll exits without pulling or restarting. Successful deployments prune dangling
images; tagged images and named volumes are preserved.

### Alert watcher health

The alert watcher runs once per minute from cron and appends critical
`AlertMail` subjects to `/share/Docker/trading-bot-alerts.log` without replaying
older alerts. Check it after reboots, deployments, and app container
replacements:

```sh
cd /share/Docker/trading-bot
sudo ./alert-watch.sh --check
sudo ./alert-watch.sh          # safe manual catch-up; the lock prevents overlap
tail -n 20 /share/Docker/trading-bot-alerts.log
```

`--check` exits zero only when a successful run is recent (within 180 seconds by
default). The scheduled run and a manual run use the same durable offset. Use
`sudo` because cron-created state and heartbeat files may be root-owned.

## State files and operator commands

| State | Meaning |
| --- | --- |
| `.desired-tag` | Tag to deploy. Absent means `latest`. A SHA pin survives polls and reboots. |
| `.last-good` | First line: last fully healthy tag. Second line: application image ID. Third line: Nginx image ID. Fourth line: engine image ID. |
| `.hold` | Application image ID that failed health checks. The same image is skipped until a different image is desired or the hold is cleared. |
| `.env` | Runtime environment. `IMAGE_TAG` must match `.desired-tag` after a pin, rollback, or `--use-latest`, because direct Compose commands read it. |
| `deploy.log`, `.deploy.lockfile` | Poll log and single-instance lock. Once the poll has run, these and the other state files may be root-owned. |
| `.alert-watch-state` | Application log inode and byte offset last consumed by the alert watcher. |
| `.alert-watch-heartbeat` | Last successful watcher run in epoch seconds; `alert-watch.sh --check` reads it. |
| `.alert-watch.lock/` | Watcher single-instance lock directory with the owner PID. |
| `/share/Docker/trading-bot-alerts.log` | Append-only critical alert notifications (`ALERT_MAIL Subject: ...`); keep existing lines. |

```sh
sudo ./deploy.sh sha-<commit>   # pin and deploy an immutable tag
sudo ./deploy.sh --use-latest   # clear the pin and hold, deploy latest
sudo ./deploy.sh --clear-hold   # retry the currently desired tag after a failure
sudo ./deploy.sh --rollback     # deploy the last fully healthy tag
DRY_RUN=1 ./deploy.sh           # before the first poll; print commands only
```

After the first poll runs, manual `deploy.sh` commands must use the poll/root
identity, for example `sudo ./deploy.sh sha-<commit>`, because `deploy.log`,
`.desired-tag`, `.last-good`, `.hold`, and `.deploy.lockfile` may be root-owned.
Manual `docker compose` commands still run as `johnson-admin` and read the
operator-owned `.env`.

During the pre-live drill phase and in-place cleanup, suspend the five-minute poll and clear the hold:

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

Re-enable the poll only after the production baseline is verified:

```sh
sudo sed -i '/deploy\.sh/ s/^# //' /etc/config/crontab
sudo cp /etc/config/crontab /tmp/cron/crontabs/admin
sudo chown 0:0 /tmp/cron/crontabs/admin
sudo chmod 600 /tmp/cron/crontabs/admin
sudo /etc/init.d/crond.sh restart
grep -q '^[^#].*deploy\.sh' /tmp/cron/crontabs/admin
```

A deployment is successful only when all seven services are healthy within 180
seconds. An application-tier failure (`app`, `nginx`, `horizon`, or `scheduler`)
retags the previous application, Nginx, and engine image IDs as `:rollback`, restarts them
with `--pull never`, and writes the failed image ID to `.hold`. A PostgreSQL or
Redis failure is an infrastructure failure: the script logs it, does not roll
back images, does not write a hold, and exits non-zero so the next poll retries.

Image rollback does not roll back database schema or data. Migrations should be
backward-compatible. For data recovery, restore a QNAP snapshot or `pg_dump`
backup, then deploy the matching image tag.

Running-paper reconcile is engine-first on upgrade and app-first on rollback.
After rolling the app back, clear pending reconcile flags before retagging the
engine, using the SQL in [Upgrading an existing deployment](#upgrading-an-existing-deployment).
This prevents an old engine from resetting strategy state without cancelling the
orders the new app asked it to reconcile.

## Logs and troubleshooting

The script appends to `deploy.log` and caps it near 1 MB. Compose service logs
remain available through Docker:

```sh
docker compose -f docker-compose.prod.yml logs --tail=200 app
docker compose -f docker-compose.prod.yml logs --tail=200 nginx
docker compose -f docker-compose.prod.yml logs --tail=200 horizon
docker compose -f docker-compose.prod.yml logs --tail=200 scheduler
```

Every service uses the `json-file` driver with `max-size: 10m`, `max-file: 3`,
and compression, so each service's Docker log is bounded near 30 MiB. The
`mem_limit` defaults are 512 MiB for `app`, `engine`, `horizon`, and `postgres`,
256 MiB for `scheduler` and `redis`, and 128 MiB for `nginx`. Override them with
`APP_MEM_LIMIT`, `ENGINE_MEM_LIMIT`, `HORIZON_MEM_LIMIT`,
`POSTGRES_MEM_LIMIT`, `SCHEDULER_MEM_LIMIT`, `REDIS_MEM_LIMIT`, and
`NGINX_MEM_LIMIT` in `.env`, then recreate the affected service. Watch
`docker stats` and `df -h /share/Docker`; a service that repeatedly reaches its
limit needs a larger override, and a disk near capacity needs image or log
cleanup before the next deployment.

Log retention depends on tick rate. Five bots ticking every second emit about
432,000 completion lines per day; at roughly 250-400 bytes per line that is
100-170 MB per day before compression. The 30 MiB-per-service rotation
therefore keeps only a few hours at that rate. Five bots at the default
10-second interval emit about 43,200 lines per day, roughly 11-17 MB, which the
same rotation retains for days. Ten one-second bots double the high-rate
figures. Operators who need longer history should ship logs to external
storage or raise `max-size`/`max-file` together with the host disk budget.

| Symptom | Action |
| --- | --- |
| Pull denied or unauthorized | Run `docker login ghcr.io` with a token that has `read:packages`; check token expiry. |
| `image ... is held after a previous failure` | Inspect the failure, then deploy a new image or run `sudo ./deploy.sh --clear-hold`. |
| `infrastructure failure` | Check PostgreSQL/Redis health and disk space. Images were not changed; the next poll retries. |
| Application unhealthy after activation | Check `app` logs and `.hold`; use `sudo ./deploy.sh --rollback` if needed. |
| Rollback cannot find images | The previous image was pruned. Deploy a known-good SHA pin and rebuild if necessary. |
| Compose v1 only | The script automatically uses `docker-compose`; confirm the file syntax is compatible. |
| Cron does not run | Check `crontab -l`, the QTS scheduled-task UI, and `deploy.log`; ensure the account can access Docker. |
| `alert-watch.sh --check` reports no heartbeat or stale | Confirm the `* * * * *` cron entry and `/tmp/cron/crontabs/admin` sync, check `app` is healthy, then run `sudo ./alert-watch.sh` and inspect stderr/state; the next scheduled run retries after any failed read. |
| No new line in `trading-bot-alerts.log` after a critical alert | Run `sudo ./alert-watch.sh --check` and a manual catch-up, confirm `.alert-watch-state` points before the alert in `storage/logs/laravel.log`, and verify non-critical mail is ignored. |

Docker access is effectively root-equivalent. Use a dedicated NAS account for
the cron where practical; otherwise document the admin identity. Registry
credentials are read-only. Never put the token, `APP_KEY`, database password, or
exchange credentials in the compose file or an image.

## Verification checklist

- [ ] `uname -m` reports `x86_64`.
- [ ] `docker compose -f docker-compose.prod.yml config` succeeds.
- [ ] All three GHCR images pull with the read-only token.
- [ ] `DRY_RUN=1 ./deploy.sh` changes no state.
- [ ] First deploy reports all seven services healthy.
- [ ] `/up` and `/login` respond.
- [ ] The production database contains no development rows.
- [ ] The first account can log in.
- [ ] The old manual `/share/Docker/trading-bot-alert-watch.sh` loop is stopped,
      `/share/Docker/trading-bot/alert-watch.sh` is executable, and
      `.alert-watch-state` and `.alert-watch-heartbeat` exist after baseline.
- [ ] `crontab -l` shows the five-minute deploy poll and the once-per-minute
      `alert-watch.sh` entry, the spool matches, and both survive a reboot.
- [ ] After a reboot and after an app container replacement,
      `sudo ./alert-watch.sh --check` exits zero and a critical alert logged
      during the outage appears once in `/share/Docker/trading-bot-alerts.log`.
- [ ] After the first poll, manual `deploy.sh` commands use the poll/root
      identity (`sudo ./deploy.sh ...`), so root-owned state files and
      `.deploy.lockfile` remain writable.
- [ ] A green `main` push deploys within one polling interval.
- [ ] The NAS `.env` is mode `600` and owned by the SSH operator `johnson-admin`
      (`ls -ln .env`), and the QTS `admin` poll can read it (root or an ACL).
- [ ] The canary image tag is pinned as `sha-<commit>`, and `IMAGE_TAG` is in
      both the drill and production `.env`; the drill, cleanup, and canary all use that same tag and never `latest`.
- [ ] The automatic `deploy.sh` poll is suspended and `.hold` is clear during the drill and cleanup, then re-enabled only after the production baseline is verified.
- [ ] `TRADING_LIVE_ENABLED=false` is confirmed before deploy and after in-place cleanup; the app config and engine heartbeat match. A true gate is allowed only during the pre-live testnet drill phase.
- [ ] `TRADING_EXCHANGE_SANDBOX=false` and production `ENGINE_MARKET_DATA_WS_URL`/`ENGINE_MARKET_DATA_REST_URL` are confirmed after cleanup and on the enabled engine.
- [ ] The pre-live drill phase has evidence for all 11 testnet drills, the baseline cleanup record is complete, and the authoritative preflight record is attached.
- [ ] The production owner can log in, the canary credential has
      `testnet = false`, and the stopped canary bot and risk limits exist.
- [ ] `php artisan live:preflight --pre-enable` exits zero on the populated production baseline after cleanup and bootstrap.
- [ ] The [live-trading runbook](live-trading.md) sequence is complete before the
      gate is enabled; a failing final `live:preflight` sets the gate false and
      stops the rollout.
- [ ] A failed deploy holds its image and does not flap on the next poll.
