# Design

## Context

See `proposal.md` for motivation. The relevant current behavior:

- `App\Domain\Risk\LiveModeGuard::assertCanStart` blocks every live-mode bot when
  `config('trading.live_enabled')` is false. It does not exempt
  `ExchangeCredential.testnet`; the Go engine repeats the same check. A testnet
  live start therefore needs the gate open somewhere.
- Production compose reads `IMAGE_TAG`, `.env`, and exposes only the web port.
  The engine reads public market data from `ENGINE_MARKET_DATA_WS_URL` and
  `ENGINE_MARKET_DATA_REST_URL`, separately from the private exchange API.
  Compose defaults those to production endpoints only when the variables are
  unset, so a copied drill `.env` would keep testnet values.
- `docs/live-trading.md` is a test fixture (`tests/Unit/LiveTradingDocsTest.php`)
  and the `deployment` spec owns its go-live requirements.
- The current NAS application stack has no real-money exchange credentials, no
  real exchange account, and no real-money portfolio. Paper bots and the
  operator login do not count as real. That is the eligibility condition for
  using it as a temporary pre-live drill environment.
- The issue's last readiness check was at `4b31e2f`; the live-order scheduler
  changed in #58 (`f38bf94`) and the current release is `0bebdf3`.

Constraints: the live gate is false on any stack that holds real money; no
live-gate behavior changes; no real-money drills; no committed secrets or
account data; the gate-true exception ends at the hard reset before real
credentials are added.

## Goals / Non-Goals

**Goals:**

- Make the go-live sequence executable without putting real money behind an
  open gate.
- Use the existing NAS stack as a temporary, disposable testnet drill
  environment that runs the exact production image and can start live-mode bots.
- Tear the drill environment down completely and recreate a clean production
  baseline before real-money enablement.
- Create the production identity, real credential, canary bot, and risk limits
  before the authoritative preflight, so the preflight tests the baseline that
  will actually trade.
- Make every drill inducible by an operator with documented steps.
- Make evidence identify the build, environment, and reset boundary
  unambiguously.

**Non-Goals:**

- Changing `LiveModeGuard`, engine gate handling, or testnet/sandbox behavior.
- Automating drill execution or adding a permanent staging environment.
- MAX exchange support or real-money drill trading.
- Adding new application configuration keys.
- Preserving drill data across the reset.

## Decisions

### 1. Use the existing NAS stack as a temporary pre-live drill environment

The NAS Compose project is the same stack that will later run production, but
during the drill phase it is **pre-live**, not production. Eligibility means it
holds no real-money exchange credentials, no real exchange account, and no
real-money portfolio. Paper bots and the operator login are not real. In that
condition it may run the exact canary image tag with testnet-only credentials,
`TRADING_LIVE_ENABLED=true`, and `TRADING_EXCHANGE_SANDBOX=true`.

The drill phase setup is:

- Pin the stack to `IMAGE_TAG=sha-<commit>`, the exact image that will run the
  canary, and put that value in the same `.env`. `deploy.sh` exports the tag
  only for its own Compose call; direct `docker compose` commands otherwise fall
  back to `latest`. Confirm `.desired-tag`, `.env`, and `docker compose config`
  agree; do not drill on `latest`.
- Suspend the automatic five-minute `deploy.sh` poll and clear `.hold` before
  changing the gate. A poll can redeploy, restart, or roll back the stack
  mid-drill; re-enable it only after the fresh production baseline is verified.
- Use testnet-only exchange credentials. The `ExchangeCredential` row used by
  the drill bot must have `testnet = true`; no production key is present.
- Point public market data at Binance testnet:
  `ENGINE_MARKET_DATA_WS_URL=wss://stream.testnet.binance.vision/ws` and
  `ENGINE_MARKET_DATA_REST_URL=https://testnet.binance.vision`.
- Create a primary drill user, a second drill user, funded testnet spot wallets,
  drill bots, and risk limits through the normal UI. The second user owns an
  independent testnet credential because the app keeps one credential per
  user/exchange and one live bot per credential; use it for independent drills
  and for invalid credentials. Do not copy production data.
- Recreate the gate-reading services after changing `.env`, then verify the app
  config and engine heartbeat both report live trading enabled, and verify
  sandbox mode three ways: `docker compose config`, app config, and the engine
  startup log. Confirm the drill credential has `testnet = true`.

After the drills, **knock the stack down and create a fresh one**:

- Stop the stack with `docker compose -f docker-compose.prod.yml down`, then
  remove the named volumes with `down -v` (or remove the resolved
  PostgreSQL/Redis/application-storage volumes explicitly). Copy evidence out
  first; it lives outside the volume path.
- Remove the drill `.env`, any `.env.bak`, and any other drill environment
  copies. Write a **fresh production `.env` from the maintained NAS production
  template**, never by copying the drill `.env`. If `.env.example` is used as
  the key list, replace every local default; do not treat it as the production
  baseline.
- Restore or omit every drill override: production market-data endpoints
  (`wss://stream.binance.com:9443/ws`, `https://api.binance.com`),
  `APP_ENV=production`, production `APP_URL`, and production mailer values. Set
  `IMAGE_TAG=sha-<commit>` in the fresh `.env`; do not let direct Compose start
  the baseline on `latest`. Keep the deploy poll suspended through the reset.
- Generate a new `APP_KEY` once for the fresh empty database. Set the NAS `.env`
  to mode `600`, as required by `docs/deployment.md`; mode `644` is only for the
  local bind-mounted stack. Production containers receive variables through
  `env_file`, so `www-data` does not need to read the file.
- Set `TRADING_LIVE_ENABLED=false` and `TRADING_EXCHANGE_SANDBOX=false`, start
  the fresh baseline, and verify with `docker compose config` that the
  production endpoints, `APP_ENV`, `APP_URL`, gate, sandbox, and image tag are
  correct.
- Verify there is no drill user, bot, order, credential, or portfolio row, and
  record the reset evidence described below. Record the authoritative preflight
  separately after the bootstrap; do not make the reset record depend on a later
  step.

Then **bootstrap the production baseline** before the authoritative preflight:

- Register the production owner account through registration or the explicit
  first-account command.
- Add the real Binance credential with `testnet = false`, and fund the account.
- Create the canary bot in live mode with the chosen strategy and risk limits,
  typing the exact `<bot name> on <exchange>` confirmation at creation. Do not
  start it. Starting it later requires the same confirmation again.
- Run `live:preflight --pre-enable` on this populated baseline. This is the
  authoritative preflight because it sees the production identity, credential,
  bot, and risk configuration that will trade.

The gate-true exception is conditional on the stack having no real-money
credentials, account, or portfolio. If any appears before the reset, stop the
drill phase and use a dedicated stack instead.

Alternatives considered:

- **A dedicated Compose project** is stronger isolation and remains the fallback
  if the NAS stack ever holds real money. The current stack is disposable, so
  the extra stack and its resources are unnecessary now.
- **A second host** is stronger still but adds hardware and network setup.
- **Opening the gate on a stack with real keys** is rejected: it puts real money
  behind a test drill and violates the production gate-false rule.
- **Exempting testnet from the live gate in code** is rejected: it weakens a
  safety guard and is unnecessary while the pre-live stack can be reset.

### 2. Use two preflights around the drill phase

The runbook sequence is:

1. **Pre-drill baseline:** deploy the canary image with the gate false and pass
   `live:preflight --pre-enable`. This validates the deployment, mailer, HTTPS,
   Horizon, and scheduler before the stack is opened for drills.
2. **Drill phase:** flip the same stack to gate true, sandbox true, testnet-only
   credentials, and run all 11 drills with evidence.
3. **Hard reset and production baseline:** stop the stack, remove its data
   volumes, create a new application key and fresh production `.env` with gate
   false, sandbox false, production market data, and production identity values,
   then start fresh and verify the empty state.
4. **Production bootstrap and authoritative preflight:** create the production
   owner, real credential with `testnet=false`, funded balance, canary bot, and
   risk limits; then rerun `live:preflight --pre-enable` on the populated
   baseline. This post-bootstrap preflight is the authoritative one.
5. **Enablement:** make the named decision, set gate true and sandbox false,
   recreate `app engine horizon scheduler`, run the default `live:preflight`,
   then start the canary.

The first preflight is useful because it catches deployment problems before the
drill phase; the second is required because the reset replaces the environment
it tested and because the production identity does not exist yet. The runbook's
numbered headings are updated to this sequence; the docs test's ordered-heading
assertions change with them rather than preserving the old five headings.

### 3. Induce real conditions rather than adding test hooks

The runbook documents operator actions using normal exchange and Compose
controls:

- **Fill / partial fill:** a second Binance testnet account places a small
  **limit IOC** counter-order at or through the bot's resting price. A
  counter-order smaller than the resting quantity produces the partial fill.
  Never use a market order for the counter-order.
- **Stale feed:** recreate the engine with the public market-data URLs pointed
  at a closed local endpoint (`wss://127.0.0.1:9/ws`,
  `https://127.0.0.1:9/api`). Private order placement and cancellation remain
  reachable. With the default tick interval, the third consecutive failed tick
  pauses the bot as `tick_failure` and cancels orders; that is the expected
  observation. The 180s `stale_tick` check does not fire first under the default
  cadence. If a true `stale_tick` pause is required, the runbook must document a
  scheduler-stall method or an exact tick interval where the 180s check fires
  before the third failure. Restore the URLs afterwards; the bot remains paused,
  so resume the same bot through the dashboard confirmation. A paused live bot
  blocks a replacement on the same credential, so stop it first if it cannot be
  resumed.
- **Daily loss:** use the second drill user's dedicated bot, because a paused
  primary bot blocks a new live bot on the same credential. Unset stop-loss and
  take-profit, place range guards outside the induced move, avoid unfilled lower
  grid buys, and set the smallest accepted daily-loss limit. Fill one buy, then
  use the second account to move the mark below the average entry with a
  crossing **limit** order until the unrealized loss exceeds the limit. The next
  tick pauses and cancels; verify the pause reason is `daily_loss` and the risk
  event is `risk.daily_loss_limit`, not `protective_exit`.
- **Kill switch, cancel, restart, invalid credentials, manual flatten:** use the
  dashboard, Compose restart, a separate drill user with a deliberately wrong
  testnet secret, and the existing manual-flatten procedure. Never replace the
  good credential on an existing user; the app keeps one credential per
  user/exchange.

No engine or application test hooks are added.

### 4. Pin evidence to the canary image and store it outside the reset path

Evidence has two parts:

- **Per-drill records** add the drill host and phase, image tag, running image
  ID, gate value, sandbox value, credential label(s) and testnet flag, exact
  confirmation text, induction method, and bundle location. The bundle lives
  outside the Compose project and its volumes, for example
  `/share/Docker/trading-bot-evidence/sha-<commit>/` (or another private
  operator store), and contains one record per drill plus artifacts.
- **A hard-reset record** contains the reset start and finish in UTC, operator,
  resolved volumes removed, key rotation yes/no (never the key), empty-state
  checks, production `.env` values (gate false, sandbox false, production
  market data, `APP_ENV=production`, `APP_URL`, mailer), `IMAGE_TAG` and running
  image, and deploy-poll state.
- **A separate authoritative-preflight record** contains the command, exit
  status, redacted output path, and population checked. It is completed after
  the production bootstrap, so the reset record does not depend on a later step.

The hard reset must not delete the evidence. The decisive rule is: the evidence
image tag must equal the production `IMAGE_TAG` used for the canary. Any new
canary image tag requires all 11 drills to be repeated. A change to the
live-order path always produces a new canary tag and therefore fresh drills.
This directly handles #58: evidence from `4b31e2f` cannot cover `0bebdf3`.

### 5. Amend `AGENTS.md` with a scoped gate exception

`AGENTS.md` currently says gate true is never allowed in local/test work. The
drill phase is an operated pre-live environment, not a local or automated test,
but the rule must say so explicitly. The amendment is:

> Never set `TRADING_LIVE_ENABLED=true` in local development, automated tests,
> or the production stack before the named go-live decision. The only exception
> is the pre-live drill phase in `docs/live-trading.md`: the NAS stack may set
> the gate true only while it holds no real-money exchange credentials, no real
> exchange account, and no real-money portfolio, uses testnet-only credentials
> with `TRADING_EXCHANGE_SANDBOX=true`, and will be hard-reset to a fresh
> production baseline (fresh database/volumes, new app key, production market
> data and URLs, gate false, sandbox false) before any real credentials are
> added. The exception ends at that reset.

The amendment is a prerequisite implemented as task 1.0, before any gate-true
step; it is not a permanent blanket permission. The proposal Impact lists
`AGENTS.md`; the runbook and docs test cover the same condition.

### 6. Verify the drill side and the production side separately

The drill phase is testnet-only, but the production boundary is easy to get
wrong because the gate and sandbox are global switches, a credential marked
`testnet` still routes to testnet even when the sandbox is false, and a copied
`.env` can leave testnet market data in place.

The drill side verifies:

- `docker compose config` shows the canary image tag, gate true, and sandbox
  true for the engine.
- The application config prints sandbox true.
- The engine startup log shows `exchange_sandbox=true`.
- The drill bot's `ExchangeCredential.testnet` is true.

The production side verifies:

- `docker compose config` shows the canary image tag, gate true, sandbox false,
  and production market-data endpoints for the engine.
- The application config prints sandbox false.
- The engine startup log shows `exchange_sandbox=false`.
- The canary bot's `ExchangeCredential.testnet` is false; the drill credential
  was true.
- The engine heartbeat reports live trading true but has no sandbox field, so it
  is not used to prove the sandbox.

The reset rotates the application key once for the fresh empty database. The
new key is then stable across subsequent deployments; the `deployment` spec's
runtime-configuration requirement is modified to allow that one-time exception.

### 7. Enforce the content in the docs test and deployment checklist

Extend `tests/Unit/LiveTradingDocsTest.php` with section-scoped assertions for
the pre-live drill phase, the hard reset and its production `.env` values, the
production bootstrap, the gate/sandbox sequence, each recipe's expected
observation, the expanded drill and reset evidence fields, and the exact-tag
rule. Update the ordered headings to the new sequence.

Update `docs/deployment.md` only where it describes the live-trading section and
verification checklist, so it requires the drill phase, the hard reset, the
pinned canary tag, the production owner and canary credential/bot, the enabled
engine with sandbox false, and the post-bootstrap preflight.

## Risks / Trade-offs

- **The single stack is destroyed and recreated.** → Acceptable because it holds
  no real-money credentials, account, or portfolio today. The reset must be
  explicit, destructive, and verified before real credentials are added; evidence
  lives outside the volume path.
- **Testnet market data or URLs survive the reset.** → Write a fresh production
  `.env` from the template, remove drill `.env` copies, restore production
  endpoints, and verify `docker compose config` before the baseline starts.
- **The production identity is missing after the reset.** → Create the owner,
  real credential, canary bot, and risk limits before the authoritative
  preflight; never treat an empty-database preflight as authoritative.
- **The gate-true exception is broader than a dedicated stack.** → Bound it to
  the no-real-money condition, testnet-only credentials, sandbox true, and the
  hard reset; record the exception in `AGENTS.md` before the gate opens;
  re-review the change.
- **Drill state could survive the reset.** → Remove the PostgreSQL, Redis, and
  application-storage volumes, use a new `APP_KEY`, and verify no drill user,
  bot, order, credential, or portfolio row before the production bootstrap.
- **The pre-reset preflight could be mistaken for the final one.** → The runbook
  labels the post-bootstrap preflight authoritative and requires both.
- **The key rotation conflicts with key stability.** → The spec allows the
  one-time reset rotation and requires the new key to remain stable afterward.
- **Testnet matching may not produce a partial fill on the first attempt.** →
  Use the smallest limit IOC counter-order quantity; repeat until a partial fill
  is observed. Do not mark the drill pass without the observation.
- **A daily-loss drill can hit a protective exit first.** → Unset stop-loss and
  take-profit, keep range guards outside the move, and verify the pause reason
  is the daily-loss limit.
- **`TRADING_EXCHANGE_SANDBOX` is a global engine switch.** → The drill phase
  sets it true; the reset and enable step explicitly set it false and verify it
  before the default preflight.
- **A testnet credential still routes to testnet with sandbox false.** → Verify
  the canary credential has `testnet = false`; do not rely on the sandbox flag
  alone.
- **Evidence can contain account data.** → Store it outside the repository, use
  non-secret credential labels, and never include keys or secrets. Redact
  `docker compose config` output to the image tag, gate/sandbox values, and
  project/volume names.
- **NAS memory is shared with the stack that will run production.** → Record
  free memory before the drill phase; do not run a second stack concurrently; if
  capacity is insufficient, move the drill phase to a separate host.
- **The `.env` mode differs between local and NAS.** → Use `600` on the NAS and
  `644` only for the local bind-mounted development stack; never copy the local
  mode to the NAS.

## Migration Plan

Documentation, test, and `AGENTS.md` changes only. Merge and deploy the runbook
changes with the gate false, run `live:preflight --pre-enable`, execute the
pre-live drill phase on the same stack, perform the hard reset and complete the
reset record, bootstrap the production owner/credential/canary bot, run the
authoritative `live:preflight --pre-enable`, then follow the enablement and
canary steps. Rollback is the existing image rollback; no schema or data
migration is involved. The reset intentionally destroys drill data.

## Open Questions

None.
