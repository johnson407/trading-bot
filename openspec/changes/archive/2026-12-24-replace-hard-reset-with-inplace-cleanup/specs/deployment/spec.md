# Spec Delta

## ADDED Requirements

### Requirement: Baseline cleanup record

The runbook SHALL define a baseline cleanup record covering the cleanup method, preserved production credentials and `APP_KEY`, baseline state, configuration, image, watcher, and deploy-poll state. The authoritative preflight record SHALL remain separate.

#### Scenario: Cleanup record is complete

- **WHEN** in-place cleanup finishes
- **THEN** the record shows the cleanup method, preserved credentials and
  `APP_KEY`, production volumes untouched (`none`) or only dedicated drill-stack
  volumes removed, NAS `.env` mode `600`, image tag, deploy-poll state, actual
  baseline counts, zero testnet credentials, zero open orders, and every
  production `.env` value required to prove drill overrides and testnet identity
  are gone

#### Scenario: Preflight record follows bootstrap

- **WHEN** the populated production baseline exists and the authoritative
  preflight has run
- **THEN** the separate preflight record contains its command, exit status,
  redacted output path, and the population checked, without making the cleanup
  record depend on a later step

#### Scenario: Cleanup record precedes enablement

- **WHEN** the named operator enables the production gate
- **THEN** the baseline cleanup record and the authoritative preflight record
  from the populated production baseline are attached to the decision evidence

### Requirement: Runtime configuration, secrets, and preserved application key

Production secrets and environment configuration SHALL be supplied at runtime,
not baked into images. Except for the one-time drill reset, the application key
SHALL remain stable. The production database SHALL start empty; development data
or exchange credentials SHALL NOT be copied into it. The composition SHALL
require a non-empty internal engine token, and the engine SHALL refuse to start
before any trading worker when its listener is reachable beyond loopback without
a token.

#### Scenario: Secrets are not in the image

- **WHEN** a production image is inspected
- **THEN** it contains no production application key, database password,
  exchange credential, or registry token

#### Scenario: Key remains stable

- **WHEN** a new image is deployed after the reset
- **THEN** the existing application key is reused so encrypted data remains
  readable

#### Scenario: Fresh production database

- **WHEN** the production database is first created
- **THEN** it contains no development rows, and the first account is created
  through registration or an explicit command

#### Scenario: Missing token blocks the composition

- **WHEN** the production composition is started without
  `ENGINE_INTERNAL_TOKEN`
- **THEN** Compose rejects the configuration before any container starts

#### Scenario: Non-Compose engine fails closed before trading

- **WHEN** a production engine starts outside the production composition with a
  listener reachable beyond loopback and no internal token
- **THEN** it exits with a configuration error before starting the command
  consumer, scheduler, market feed, or any tick

#### Scenario: Token is supplied at runtime

- **WHEN** the production composition is configured with an internal token
- **THEN** Laravel and the engine receive the same token from runtime
  configuration, and the engine accepts an authenticated plan request

#### Scenario: Application key is preserved across cleanup

- **WHEN** in-place cleanup returns the stack to the production baseline
- **THEN** the existing application key is preserved and reused across
  subsequent deployments; rotation is only for an intentional fresh database
  reset, never a routine cleanup step

### Requirement: Live go-live, in-place cleanup, and recovery runbook

The deployment runbook SHALL be `docs/live-trading.md` and SHALL cover the
pre-live drill phase, in-place cleanup to the production baseline, the
production identity and canary bootstrap, testnet evidence, canary limits and
abort rules, kill switch, manual flattening, restart reconciliation, rollback,
and a named escalation owner. Real-money enablement SHALL follow the sequence in
the go-live order scenario.

#### Scenario: Go-live order is executable

- **WHEN** an operator prepares real-money trading
- **THEN** the runbook requires the stack at the canary image tag with the gate
  false and `live:preflight --pre-enable` passing, the pre-live drill phase with
  the gate true, sandbox true, testnet-only credentials, and evidence for all 11
  drills
- **AND** it requires in-place cleanup to the production baseline (preserving
  production database/volumes, `APP_KEY`, owner, real credential, and risk
  limits where they exist; tearing down only a dedicated drill stack) with the
  gate false, sandbox false, production market-data endpoints, drill/testnet
  bots and credentials removed, inventory reconciled or flattened, and a
  completed baseline cleanup record
- **AND** it requires the production owner account, a real credential with
  `testnet=false`, a funded balance, the canary bot in live mode, and the risk
  limits to exist or be preserved before the authoritative
  `live:preflight --pre-enable` passes on the populated baseline
- **AND** it then requires the named operator decision, the production gate
  enabled with `TRADING_EXCHANGE_SANDBOX=false`, a passing default
  `live:preflight`, and the canary start

#### Scenario: Production baseline is bootstrapped

- **WHEN** in-place cleanup finishes and the authoritative preflight is prepared
- **THEN** the production owner can log in, the canary credential has
  `testnet=false`, the canary bot exists in live mode with the risk limits set,
  and the bot is not started
- **AND** preserved production credentials and `APP_KEY` are reused without
  re-entry
- **AND** starting the bot later requires the exact `<bot name> on <exchange>`
  confirmation

#### Scenario: In-place cleanup precedes enablement

- **WHEN** the named operator enables the production gate
- **THEN** the production baseline has been returned to gate false, sandbox
  false, and production market-data endpoints in place (or a dedicated
  drill-only stack was torn down), without deleting production volumes or
  recreating preserved credentials or `APP_KEY`
- **AND** drill/testnet bots, orders, and credentials are removed, inventory is
  reconciled or flattened to dust, the baseline cleanup record is completed, the
  production identity and stopped canary bot exist or are preserved, and the
  pre-enable preflight was rerun on the populated baseline

#### Scenario: Testnet drill evidence is required

- **WHEN** an operator prepares to enable real-money trading
- **THEN** the runbook requires recorded evidence for start, ladder placement,
  fill, partial fill, cancel, kill-switch, restart with resting orders, invalid
  credentials, stale feed, daily-loss pause, and manual flatten

#### Scenario: Canary has numeric limits

- **WHEN** the first real-money canary is started
- **THEN** the runbook specifies the lesser of one percent of equity and an
  absolute cap, the observation window, a numeric abort threshold, and the exact
  rollback action

#### Scenario: Restart reconciles resting orders

- **WHEN** the live engine restarts while exchange orders remain open
- **THEN** the runbook directs the operator to verify every resting order was
  reconciled and to cancel only orders with no matching local record before
  treating the bot as healthy

#### Scenario: Manual flatten is actionable

- **WHEN** a safety pause leaves live inventory open
- **THEN** the runbook specifies the order type, exchange free-balance quantity
  source, price or protection rule, verification step, and evidence to record

#### Scenario: Deployment keeps the gate closed

- **WHEN** parity, credential, preflight, or runbook changes are deployed
- **THEN** the runbook requires the production `TRADING_LIVE_ENABLED` value to be
  confirmed false before deployment and both the app config and engine heartbeat
  to remain false after deployment, except during the documented pre-live drill
  phase

#### Scenario: Final preflight precedes the canary

- **WHEN** the operator enables the production gate and prepares to start the
  canary
- **THEN** the runbook requires `TRADING_EXCHANGE_SANDBOX=false`, the
  gate-reading services recreated, the engine startup log to show
  `exchange_sandbox=false`, the canary credential to have `testnet=false`, the
  engine public market-data endpoints to be production, and default
  `live:preflight` to pass
- **AND** it requires the gate to be set false immediately if the preflight
  fails

#### Scenario: Rollback is executable

- **WHEN** the canary aborts or the operator rolls back
- **THEN** the runbook gives the exact gate, image, order, and inventory steps,
  including manual flattening when needed

#### Scenario: Escalation owner is named

- **WHEN** an incident occurs during the canary or a live safety pause
- **THEN** the runbook names the escalation owner and the evidence to preserve

### Requirement: Pre-live drill phase and in-place cleanup

The NAS stack MAY serve as the testnet drill environment only while it holds no real-money exchange credentials, account, or portfolio. When any exist, drills SHALL use a dedicated non-production stack. The phase SHALL run the exact canary tag with testnet-only credentials, gate and sandbox enabled, and end with in-place cleanup or dedicated-stack teardown.

#### Scenario: Stack is eligible for drills

- **WHEN** an operator prepares to run the testnet drill matrix
- **THEN** the stack has no real-money exchange credentials, no real exchange
  account, and no real-money portfolio; paper bots and the operator login do
  not count as real
- **AND** the stack is pinned to the canary image tag with `IMAGE_TAG` in the
  same `.env` (direct Compose commands otherwise use `latest`), and uses
  testnet-only credentials with the live gate and sandbox enabled

#### Scenario: Drills cannot reach real money

- **WHEN** a drill starts a live-mode bot or places an order
- **THEN** every exchange request goes to Binance testnet and no real-money
  exchange credential, real exchange account, or real-money portfolio exists on
  the stack

#### Scenario: Live-mode start is possible

- **WHEN** a testnet live bot starts during the drill phase
- **THEN** the application gate and engine heartbeat both report live trading
  enabled, so the gate portion of the start guard passes
- **AND** the recipe still requires the exact `<bot name> on <exchange>`
  confirmation and a funded testnet balance

#### Scenario: Drill sandbox is verified

- **WHEN** the drill stack is prepared
- **THEN** `docker compose config` shows `TRADING_EXCHANGE_SANDBOX` true for the
  engine, the application prints sandbox true, the engine startup log shows
  `exchange_sandbox=true`, and the drill credential has `testnet = true`

#### Scenario: In-place cleanup precedes production

- **WHEN** the drill phase ends and production is prepared
- **THEN** the production database, volumes, `APP_KEY`, owner, real credentials,
  and risk limits are preserved; only a dedicated non-production drill stack may
  be torn down after evidence is copied
- **AND** drill/testnet bots and users are stopped/removed, their orders
  canceled, testnet credentials revoked or deleted, and inventory flattened or
  recorded only as dust below `MIN_NOTIONAL`
- **AND** the production `.env` is restored in place to omit every drill
  override: production market-data endpoints (`wss://stream.binance.com:9443/ws`,
  `https://api.binance.com`), `APP_ENV=production`, production `APP_URL`, and
  production mailer values, while keeping existing database values and secrets
- **AND** it sets `TRADING_LIVE_ENABLED=false` and
  `TRADING_EXCHANGE_SANDBOX=false`, keeps the NAS `.env` at mode `600`, and no
  drill user, bot, order, credential, or portfolio remains

#### Scenario: Cleanup is verified

- **WHEN** the production baseline is verified after in-place cleanup
- **THEN** the operator records the cleanup method, preserved production
  credentials and `APP_KEY`, NAS `.env` mode `600`, production `.env` values,
  any dedicated drill stack volumes removed, actual baseline counts, zero
  testnet credentials, zero running or paused bots, and zero open orders
- **AND** a brand-new baseline has all-zero counts while a preserved baseline
  keeps its actual user/credential/bot records consistent with its cleanup state
- **AND** after the production owner, real credential, and canary bot exist or
  are preserved, `live:preflight --pre-enable` passes on the populated baseline

### Requirement: Drill evidence retention, cleanup, and image match

Evidence SHALL be stored outside the stack's Compose and volume paths so cleanup
or a dedicated drill-stack teardown cannot delete it. Evidence SHALL come from
the exact image tag intended for the canary. Any new canary image tag SHALL
require all 11 drills to be repeated; a live-order change always produces a new
tag.

#### Scenario: Evidence survives cleanup

- **WHEN** a dedicated drill stack is torn down or production state is cleaned
  in place after the drill phase
- **THEN** the evidence bundle remains available outside the Compose path

#### Scenario: Evidence matches the canary image

- **WHEN** the evidence build tag differs from the image tag that will run the
  canary
- **THEN** all drills are repeated on the canary image tag before go-live

#### Scenario: Live-order change invalidates evidence

- **WHEN** a change to the live-order path lands after the drills
- **THEN** the new image tag requires all drills to be repeated before
  real-money enablement

## MODIFIED Requirements

### Requirement: Pre-live live-gate exception

Setting `TRADING_LIVE_ENABLED=true` outside local development and automated
tests SHALL be permitted only during the pre-live drill phase. The exception
SHALL be documented in `AGENTS.md`, SHALL require no real-money exchange
credentials, no real exchange account, and no real-money portfolio, SHALL
require testnet-only credentials with `TRADING_EXCHANGE_SANDBOX=true`, and SHALL
end at in-place cleanup before real credentials are added or re-enabled.

#### Scenario: Exception is scoped

- **WHEN** the drill phase sets the live gate to true
- **THEN** the stack has no real-money exchange credentials, no real exchange
  account, and no real-money portfolio, uses testnet-only credentials and
  sandbox mode, and the exception is recorded in `AGENTS.md`

#### Scenario: Exception ends before real money

- **WHEN** real credentials are added or the production baseline begins
- **THEN** the live gate is false and the exception no longer applies

#### Scenario: Production is not in the exception

- **WHEN** the production baseline or canary runs
- **THEN** the production `TRADING_LIVE_ENABLED` value is false until the named
  go-live decision, and true only after that decision with sandbox false

## REMOVED Requirements

### Requirement: Hard reset record

**Reason**: Replaced by the Baseline cleanup record and in-place cleanup preserving production credentials, volumes, and APP_KEY.

**Migration**: Use the renamed or replacement requirement in `openspec/specs/deployment/spec.md` and the in-place cleanup procedure in `docs/live-trading.md`.

### Requirement: Runtime configuration and secrets

**Reason**: Replaced by Runtime configuration, secrets, and preserved application key.

**Migration**: Use the renamed or replacement requirement in `openspec/specs/deployment/spec.md` and the in-place cleanup procedure in `docs/live-trading.md`.

### Requirement: Live go-live and recovery runbook

**Reason**: Replaced by Live go-live, in-place cleanup, and recovery runbook.

**Migration**: Use the renamed or replacement requirement in `openspec/specs/deployment/spec.md` and the in-place cleanup procedure in `docs/live-trading.md`.

### Requirement: Pre-live drill phase

**Reason**: Replaced by Pre-live drill phase and in-place cleanup.

**Migration**: Use the renamed or replacement requirement in `openspec/specs/deployment/spec.md` and the in-place cleanup procedure in `docs/live-trading.md`.

### Requirement: Drill evidence retention and image match

**Reason**: Replaced by Drill evidence retention, cleanup, and image match.

**Migration**: Use the renamed or replacement requirement in `openspec/specs/deployment/spec.md` and the in-place cleanup procedure in `docs/live-trading.md`.

