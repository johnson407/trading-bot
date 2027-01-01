# deployment Specification

## Purpose

Defines how the trading bot is tested, packaged, published, and deployed to an outbound-only QNAP NAS, including health-gated activation, failure holds, and rollback.

## Requirements

### Requirement: Continuous integration gate

Every pull request and every push to the production branch SHALL run the automated test suite. A production image SHALL be built and published only for a commit whose tests passed. A failing test SHALL prevent image publication.

#### Scenario: Pull request runs tests

- **WHEN** a pull request is opened or updated
- **THEN** the test suite runs and no production image is published

#### Scenario: Green production branch publishes

- **WHEN** tests pass for a push to the production branch
- **THEN** the production images are built and published

#### Scenario: Failing production branch is blocked

- **WHEN** tests fail for a push to the production branch
- **THEN** no image is published for that commit

### Requirement: Production application image

The production application image SHALL contain the application code, production PHP dependencies, and compiled frontend assets. It SHALL NOT depend on host `vendor`, `node_modules`, or a source bind mount at runtime. The existing development image and bind-mounted development workflow SHALL remain available.

#### Scenario: Build from a clean checkout

- **WHEN** the production image is built from a clean checkout without installed dependencies
- **THEN** the build installs production dependencies and compiles frontend assets inside the image

#### Scenario: Run without a source mount

- **WHEN** the production application container starts
- **THEN** it runs from code baked into the image rather than a host source directory

#### Scenario: Development workflow remains usable

- **WHEN** a developer starts the existing development composition
- **THEN** the bind-mounted application and its development dependencies continue to work

### Requirement: Immutable image publication

Each successful production build SHALL publish an application image and a matching web-server image to the private registry, tagged with the full commit SHA and with `latest`. Both images for a tag SHALL be available before that tag can be activated. The web-server image SHALL serve the compiled public assets from the matching application image.

#### Scenario: Commit and latest tags

- **WHEN** a production build succeeds for a commit
- **THEN** all three images are published with the full commit SHA and with `latest`

#### Scenario: Incomplete image set is not activated

- **WHEN** the application image exists but the matching web-server image does not
- **THEN** the deployer does not activate that tag

#### Scenario: Assets match the application build

- **WHEN** a tag is activated
- **THEN** the web server serves public assets produced by that same application build

### Requirement: Production composition

The production composition SHALL run the application, web server, engine, queue worker, scheduler, PostgreSQL, and Redis without source bind mounts. Persistent application storage, database, and Redis data SHALL use named volumes. Only the web server SHALL publish a host port. The engine stop grace period SHALL be at least its shutdown drain timeout. Each of the seven services SHALL bound and rotate its JSON logs and declare a memory limit.

#### Scenario: No source code on the host

- **WHEN** the production composition is running
- **THEN** no service mounts the repository source directory

#### Scenario: Data survives container replacement

- **WHEN** the application containers are recreated for a new image
- **THEN** application storage, database data, and Redis data remain in their named volumes

#### Scenario: Only the web server is exposed

- **WHEN** the production composition publishes ports
- **THEN** only the web server publishes a host port

#### Scenario: Container logs are bounded

- **WHEN** any of the seven production services writes container logs over time
- **THEN** its `json-file` log rotates at the configured maximum size and retains only the configured number of files

#### Scenario: Memory is bounded

- **WHEN** any of the seven production services approaches its configured memory limit
- **THEN** the container runtime constrains or restarts that service instead of allowing it to exhaust the host

#### Scenario: Engine drains on stop

- **WHEN** the engine service receives a stop request
- **THEN** Docker waits at least the engine drain timeout before forcing termination

### Requirement: Migration ownership

Database migrations and public storage linking SHALL run only in the application service before it reports healthy. Worker and scheduler services SHALL wait for the application health and SHALL NOT run migrations. A production start SHALL fail clearly when the application key is missing.

#### Scenario: Application migrates before healthy

- **WHEN** the application service starts a new deployment
- **THEN** it applies pending migrations and links public storage before becoming healthy

#### Scenario: Worker and scheduler do not migrate

- **WHEN** the worker and scheduler services start
- **THEN** they wait for the application to be healthy and do not run migrations

#### Scenario: Missing application key fails fast

- **WHEN** the production application starts without an application key
- **THEN** startup fails with a clear error instead of generating or accepting an unstable key

### Requirement: Outbound deployment

Deployment SHALL be initiated from the NAS using only outbound registry and network access. A scheduled task SHALL poll for the desired image tag and SHALL pull and activate a new image without requiring an inbound connection to the NAS.

#### Scenario: Scheduled poll

- **WHEN** the scheduled deployment task runs
- **THEN** it checks the desired tag and pulls only when a different image is available

#### Scenario: No inbound access required

- **WHEN** the NAS has no public address, forwarded port, or tunnel
- **THEN** deployment still proceeds using outbound registry access

### Requirement: Health-gated activation

A deployment SHALL be considered successful only when all seven services are healthy within 180 seconds of activation. Failure of the application, web server, engine, worker, or scheduler SHALL be treated as an application-tier failure. Failure of PostgreSQL or Redis SHALL be treated as an infrastructure failure and retried without image rollback.

#### Scenario: All services become healthy

- **WHEN** all seven services report healthy within the activation window
- **THEN** the deployment is recorded as successful

#### Scenario: Application-tier failure rolls back

- **WHEN** the application, web server, engine, worker, or scheduler does not become healthy in time
- **THEN** the deployer rolls back the application, web-server, and engine images

#### Scenario: Infrastructure failure retries

- **WHEN** PostgreSQL or Redis is unhealthy during activation
- **THEN** the deployer reports an infrastructure failure and retries on a later poll without changing images

### Requirement: Failed-image hold

After an application-tier failure, the deployer SHALL record the failed image identity in a hold state and SHALL skip redeploying that same image on subsequent polls. The hold SHALL clear when a different image becomes desired or an operator explicitly clears it. A pinned desired tag SHALL persist across polls and NAS reboots.

#### Scenario: Same failed image is skipped

- **WHEN** the failed image is still the desired image on the next poll
- **THEN** the deployer skips activation and records that it is held

#### Scenario: New image clears the hold

- **WHEN** a different image becomes the desired image
- **THEN** the deployer attempts the new image

#### Scenario: Operator clears the hold

- **WHEN** an operator explicitly clears the hold for the failed image
- **THEN** the next poll retries that image

#### Scenario: Pin survives a reboot

- **WHEN** an operator pins a specific tag and the NAS reboots
- **THEN** later polls continue to use the pinned tag

### Requirement: Rollback

On application-tier failure, the deployer SHALL restore the last fully healthy application, web-server, and engine images without pulling an ephemeral tag. It SHALL NOT attempt to roll back database schema or data. The last-good record SHALL be updated only after a fully healthy deployment.

#### Scenario: Restore the previous images

- **WHEN** a new deployment fails at the application tier
- **THEN** the deployer restores the last fully healthy application and web-server images

#### Scenario: Database is not rolled back

- **WHEN** the deployer rolls back images
- **THEN** database schema and data are left as they are

#### Scenario: Failed deployment does not become last-good

- **WHEN** a deployment fails health checks
- **THEN** the last-good record continues to point at the previous fully healthy deployment

### Requirement: Operator controls

Operators SHALL be able to pin a specific image tag, return to the latest image, clear a hold, and request rollback to the last fully healthy deployment. Deployment state and logs SHALL persist across NAS reboots.

#### Scenario: Pin a tag

- **WHEN** an operator pins a specific image tag
- **THEN** subsequent deployments use that tag instead of `latest`

#### Scenario: Return to latest

- **WHEN** an operator returns to the latest image
- **THEN** the pin and any active hold are cleared

#### Scenario: Request rollback

- **WHEN** an operator requests rollback
- **THEN** the deployer activates the last fully healthy deployment

#### Scenario: State survives reboot

- **WHEN** the NAS reboots
- **THEN** deployment state and logs remain available

### Requirement: Registry access

The NAS SHALL authenticate to the private registry with read-only package credentials sufficient to pull images. Registry credentials SHALL NOT grant write access to packages or access to repository contents.

#### Scenario: Pull with read-only credentials

- **WHEN** the NAS pulls a private image with its registry credential
- **THEN** the pull succeeds

#### Scenario: Invalid credentials fail clearly

- **WHEN** the registry credential is missing, expired, or lacks package read access
- **THEN** the deployer reports an authentication failure and does not activate an image

#### Scenario: Write access is not required

- **WHEN** the NAS credential is used
- **THEN** it cannot publish or modify registry packages

### Requirement: Preserved trading behavior

This change SHALL NOT alter grid, strategy, risk, exchange, or bot-runtime behavior. Live trading SHALL remain disabled unless explicitly enabled in the production configuration.

#### Scenario: Existing behavior is unchanged

- **WHEN** the change is deployed
- **THEN** existing bot, strategy, risk, and exchange tests continue to pass

#### Scenario: Live trading stays off by default

- **WHEN** production configuration does not explicitly enable live trading
- **THEN** bots operate in paper mode only

### Requirement: Production alert watcher autostart and catch-up

The NAS SHALL run a host alert watcher on a once-per-minute schedule that starts automatically after a host reboot. Each run SHALL read the application log from a durable byte position, append critical `AlertMail` entries to `/share/Docker/trading-bot-alerts.log` in the existing `ALERT_MAIL Subject: ...` format prefixed with UTC append time, and advance the position only after complete records are processed. A failed read SHALL leave the position unchanged.

#### Scenario: Scheduled run appends a critical alert

- **WHEN** the scheduled watcher runs and the application log contains a new critical `AlertMail` entry
- **THEN** it appends the matching `ALERT_MAIL Subject: ...` line prefixed with the UTC time of the append to `/share/Docker/trading-bot-alerts.log`

#### Scenario: Watcher resumes after a host reboot

- **WHEN** the NAS reboots and the host cron session restarts without an operator starting the watcher
- **THEN** the scheduled watcher runs again, catches up from the saved position, and records a fresh heartbeat

#### Scenario: Non-critical mail is ignored

- **WHEN** the application log contains new non-critical mail or another log entry
- **THEN** the watcher appends no `ALERT_MAIL` line

#### Scenario: Catch up after application container replacement

- **WHEN** the application container is unavailable during one or more runs and a critical alert is logged before it returns
- **THEN** a later successful run processes that alert from the saved position without loss

#### Scenario: Failed read does not advance

- **WHEN** the application log cannot be read completely during a run (the read fails or returns fewer bytes than the snapshot delta)
- **THEN** the watcher leaves the saved position unchanged and exits without appending a partial alert

### Requirement: Alert watcher position initialization and rotation

The watcher SHALL establish a durable starting position without replaying historical alerts. It SHALL detect a truncated or replaced application log and reset its position safely, and SHALL not consume an incomplete trailing record.

#### Scenario: First run baselines at the current end

- **WHEN** the watcher runs with no saved position
- **THEN** it records the current end of the application log and appends no historical alerts

#### Scenario: Log truncated or replaced

- **WHEN** the application log is shorter than the saved position or has a new file identity
- **THEN** the watcher resets its position and processes the new log from the beginning

#### Scenario: Incomplete trailing record

- **WHEN** the application log ends partway through a record
- **THEN** the watcher processes only complete records and resumes from the start of the incomplete record on the next run

### Requirement: Alert watcher single instance

The watcher SHALL hold a single-instance lock on the NAS so scheduled and manual runs cannot process the same log bytes concurrently or append duplicate alert lines.

#### Scenario: Overlapping run is skipped

- **WHEN** a watcher run starts while another instance holds the lock
- **THEN** the new run exits without reading the application log or appending alert lines

#### Scenario: Stale lock is recovered

- **WHEN** a previous watcher process no longer exists but its lock remains
- **THEN** the next run clears the stale lock and processes alerts normally

### Requirement: Alert watcher health check

The watcher SHALL record a successful-run heartbeat and provide a check mode that exits non-zero when no successful run is recent. Operators SHALL be able to verify watcher health after reboots and deployments.

#### Scenario: Fresh watcher reports healthy

- **WHEN** the check mode runs after a recent successful watcher run
- **THEN** it reports the watcher state and exits zero

#### Scenario: Missing or stale watcher reports unhealthy

- **WHEN** the check mode runs with no heartbeat or a heartbeat older than the allowed interval
- **THEN** it exits non-zero with a clear diagnostic

### Requirement: Deployment runbook

Operators SHALL have a runbook covering prerequisites, first installation, registry authentication, scheduled polling, alert watcher installation and verification, updates, holds, rollback, and recovery. The runbook SHALL identify the persistent paths used for configuration, state, and logs.

#### Scenario: First installation

- **WHEN** an operator follows the runbook on a supported NAS
- **THEN** the stack starts from published images and becomes healthy

#### Scenario: Recover from a held deployment

- **WHEN** an operator follows the runbook after an application-tier failure
- **THEN** they can inspect the failure, clear or retain the hold, and restore service

#### Scenario: Retire the manual alert watcher

- **WHEN** an operator installs the tracked watcher on the NAS
- **THEN** the old manual loop and its processes are stopped before the cron entry is enabled

#### Scenario: Verify the alert watcher after restart

- **WHEN** an operator follows the runbook after a NAS reboot or application deployment
- **THEN** the scheduled watcher health check passes and a critical alert logged during the restart or container replacement appears once in `/share/Docker/trading-bot-alerts.log`

### Requirement: Live-trading configuration parity

Production SHALL source the application and engine live gate from the same `TRADING_LIVE_ENABLED` value, defaulting to false when unset. A configuration test SHALL assert the production app, engine, Horizon, and scheduler services use the same gate source and SHALL fail on disagreement. A Go heartbeat test SHALL prove the engine reports the parsed gate value. `live:preflight` SHALL compare the runtime heartbeat flag with the application gate and fail when they differ.

#### Scenario: Live trading is disabled by default

- **WHEN** `TRADING_LIVE_ENABLED` is unset in production configuration
- **THEN** the application config, the production engine composition, and the running engine heartbeat all report live trading as disabled

#### Scenario: Enabled configuration agrees everywhere

- **WHEN** `TRADING_LIVE_ENABLED` is set to true for production
- **THEN** the application config, the production engine composition, and the running engine heartbeat all report live trading as enabled

#### Scenario: Compose and config disagreement fails the test

- **WHEN** the production engine service live-gate entry differs from the application config
- **THEN** the configuration test fails and names the mismatched values

#### Scenario: Runtime gate mismatch fails preflight

- **WHEN** the engine heartbeat reports a different live-gate value than the application config
- **THEN** `live:preflight` reports a blocking failure with remediation

### Requirement: Live readiness preflight

The system SHALL provide a read-only `live:preflight` command. Required checks: app gate, engine heartbeat freshness and live flag, app/engine gate match, transport security outside local/testing (HTTPS, or private/loopback HTTP not public), Horizon, scheduler heartbeat, and conflicting live credentials. Any failure SHALL exit non-zero with check and remediation. Output SHALL redact secrets. The command SHALL NOT change bot status, desired status, orders, credentials, or kill-switch state.

#### Scenario: Ready configuration passes

- **WHEN** every required live-readiness check passes
- **THEN** the command exits zero and reports each check as passing

#### Scenario: Each blocker exits non-zero

- **WHEN** any blocking check fails, including a closed app gate, stale heartbeat, disabled engine live flag, public non-HTTPS URL, inactive queue worker, stale scheduler, or conflicting live credential
- **THEN** the command exits non-zero and names that check and its remediation

#### Scenario: Private LAN HTTP passes transport security

- **WHEN** `APP_URL` uses HTTP on a private or loopback address that is not publicly exposed
- **THEN** the transport-security check passes

#### Scenario: Engine live flag mismatch blocks

- **WHEN** the application gate is enabled but the engine heartbeat reports live trading disabled
- **THEN** the command exits non-zero with an engine-gate mismatch remediation

#### Scenario: Stale scheduler blocks

- **WHEN** the scheduler heartbeat is missing or older than the three-minute grace
- **THEN** the command exits non-zero and identifies the scheduler as inactive

#### Scenario: Secret values are redacted

- **WHEN** the preflight reports configuration values that contain secrets
- **THEN** API keys, secrets, passphrases, database passwords, and the application key are redacted

#### Scenario: Preflight is read-only

- **WHEN** the preflight runs against a configured account
- **THEN** it reads configuration and state only and makes no change to bots, orders, credentials, or the kill-switch

### Requirement: Pre-enablement preflight mode

`live:preflight --pre-enable` SHALL expect the live gate closed. It SHALL treat a closed application gate and matching disabled engine heartbeat as expected and SHALL block on every other required check. Default `live:preflight` SHALL require the application gate and engine heartbeat enabled and SHALL fail on mismatch.

#### Scenario: Pre-enablement passes with the gate closed

- **WHEN** `live:preflight --pre-enable` runs with the application gate and engine heartbeat disabled and every other check passes
- **THEN** the command exits zero and reports the closed gate as expected

#### Scenario: Pre-enablement still blocks other failures

- **WHEN** `live:preflight --pre-enable` runs with the gate closed and another required check fails
- **THEN** the command exits non-zero and names that check and its remediation

#### Scenario: Final preflight requires the gate enabled

- **WHEN** default `live:preflight` runs after the operator enables the gate and before any live bot starts
- **THEN** the command exits non-zero if the application gate or engine heartbeat is disabled or mismatched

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

### Requirement: Live drill evidence

The runbook SHALL define a per-drill record containing the drill name, UTC
timestamp, operator, drill host and phase, image tag, gate and sandbox values,
credential label(s) and testnet flag, induction method, expected and observed
results, order and fill identifiers, artifact location, and pass or fail.

#### Scenario: Evidence record is complete

- **WHEN** an operator records a drill result
- **THEN** the record includes every required field, and a record missing the
  date, build tag, or artifact link is rejected as not evidence

#### Scenario: Induced conditions are reproducible

- **WHEN** a drill requires a fill, partial fill, stale feed, daily-loss breach,
  kill switch, or restart with resting orders
- **THEN** the runbook provides a repeatable induction recipe and the expected
  observation for that drill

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
