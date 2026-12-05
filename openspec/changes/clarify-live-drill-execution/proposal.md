# Proposal

## Why

The go-live runbook cannot be executed as written. A live-mode bot requires
`TRADING_LIVE_ENABLED=true` even when its credential points at Binance testnet,
but the drill sequence places testnet drills before gate enablement while
production must stay at `TRADING_LIVE_ENABLED=false`. The runbook also never
names where drills run, how each induced condition is produced, or how the drill
environment is identified in evidence.

The current NAS application stack has no real-money exchange credentials, no
real exchange account, and no real-money portfolio. Paper bots and the operator
login do not count as real. That makes the stack usable as a temporary pre-live
drill environment: it can run the exact canary image with the gate open and
testnet-only credentials, then be torn down and recreated as a clean production
baseline. Without that explicit phase and reset, the only way to run the drills
is to open a gate on a stack that will hold real money.

The reset must be complete. A copied drill `.env` can leave testnet market-data
URLs, `APP_URL`, `APP_ENV`, or mailer values behind; with a non-testnet
credential and sandbox false, real orders could be priced from testnet data. The
reset must also remove the drill identity, after which the production owner
account, real exchange credential, canary bot, and risk limits are created on
the fresh baseline before the authoritative preflight.

The last readiness check also predates the #58 live-order scheduler rewrite, so
evidence must cover the exact image tag that will trade.

## What Changes

- Define a **pre-live drill phase** on the existing NAS stack. It runs the exact
  release image tag intended for the canary, uses testnet-only exchange
  credentials, sets `TRADING_LIVE_ENABLED=true` and
  `TRADING_EXCHANGE_SANDBOX=true`, and is permitted only while the stack holds
  no real-money exchange credentials, no real exchange account, and no
  real-money portfolio.
- Require a **hard reset** after the drills: stop the stack, remove the
  PostgreSQL, Redis, and application-storage volumes and the database, generate
  a new application key, and write a **fresh** production `.env` from the
  production template rather than copying the drill `.env`. The production
  `.env` restores or omits every drill override: production market-data
  endpoints, `APP_ENV=production`, production `APP_URL`, and production mailer
  values. It sets `TRADING_LIVE_ENABLED=false` and
  `TRADING_EXCHANGE_SANDBOX=false`. The reset is verified with
  `docker compose config` before the baseline starts.
- Add a **production bootstrap** after the reset: register the production owner
  account, add the real exchange credential with `testnet = false`, fund it,
  create the canary bot in live mode with the exact `<bot name> on <exchange>`
  confirmation, and set the risk limits. Do not start the bot.
- Correct the go-live order: pre-drill baseline with the gate false and
  `live:preflight --pre-enable`; drill phase and all 11 testnet drills with
  evidence; hard reset to a fresh production baseline; production identity and
  canary inputs; authoritative `live:preflight --pre-enable` on the populated
  baseline; named production gate decision; enable the gate with
  `TRADING_EXCHANGE_SANDBOX=false`; default preflight; canary.
- Amend `AGENTS.md` with a narrow exception, as a prerequisite before any
  gate-true step: the gate may be true only during the pre-live drill phase,
  only while the stack has no real-money credentials/account/portfolio, only
  with testnet-only credentials and sandbox true, and only until the hard reset.
- Add drill induction recipes for every matrix row, including fill, partial
  fill, stale feed, daily-loss breach, kill switch, and restart with resting
  orders.
- Record both per-drill evidence and a hard-reset record. The reset record
  covers the volumes removed, key rotation, empty-state checks, production
  `.env` values, and the authoritative preflight. Store evidence outside the
  stack path so the reset cannot delete it.
- Require evidence from the exact image tag that will run the canary. Any new
  canary image tag requires all drills to be repeated; a live-order change
  always produces a new tag.
- Verify the drill side and the production side separately: drill credential
  `testnet=true` plus app config and engine log sandbox true; production
  credential `testnet=false`, app config and engine log sandbox false, and
  production market-data endpoints.
- Treat the application-key rotation as a one-time part of the reset. The new
  key is generated for the fresh empty production database and remains stable
  across subsequent deployments.
- Update `tests/Unit/LiveTradingDocsTest.php` and the deployment docs/checklist
  so the corrected sequence, reset, production bootstrap, and evidence fields
  stay enforced.
- No application or engine behavior changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `deployment`: the live go-live runbook requirement gains a pre-live drill
  phase on the existing NAS stack, a mandatory hard reset to a fresh production
  baseline, production identity bootstrap, a scoped live-gate exception, drill
  induction recipes, and expanded drill/reset evidence. The runtime
  configuration requirement gains a one-time reset exception to application-key
  stability.

## Impact

Documentation and process only: `docs/live-trading.md`, `docs/deployment.md`,
`tests/Unit/LiveTradingDocsTest.php`, `AGENTS.md`, and the `deployment` spec. No
application, engine, configuration, migration, or exchange behavior changes.
Issue #57's operational sequence and evidence bundle are updated to match.
