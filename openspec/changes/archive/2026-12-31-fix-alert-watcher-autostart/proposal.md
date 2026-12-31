# Proposal

## Why

The production alert watcher is an untracked manual `tail -n 0 -F` loop over `docker compose exec app`. It does not return after a host reboot, starts again at EOF after the `app` container is replaced during a deploy, and can run more than once. As a result, critical `AlertMail` output can be silently missed (alert `id 6` was lost during the 2026-12-27 deployment, and the watcher was absent after the 2026-12-28 and 2026-12-31 host restarts), leaving the live-trading alert channel without reliable coverage.

## What Changes

- Track a POSIX `deploy/qnap/alert-watch.sh` catch-up script for the QNAP host and install it alongside `deploy.sh`.
- Replace the manual long-lived `tail -n 0 -F` stream with a once-per-minute short-lived catch-up read through `docker compose -f "$COMPOSE_FILE" exec -T app` (using the QTS Docker PATH discovery from `deploy.sh`). Each run reads `storage/logs/laravel.log` from a persistent host-side byte offset, extracts the existing critical `AlertMail` pattern, and appends the same `ALERT_MAIL Subject: ...` lines to `/share/Docker/trading-bot-alerts.log`.
- Persist the byte offset and log file identity beside the script; process only complete records, leave the offset unchanged when the read fails or is short, or the `app` container is unavailable, and reset safely on log truncation or replacement. Baseline the offset at the current EOF on first install so historical alerts are not replayed.
- Enforce a single watcher instance with a `mkdir`/PID lock (QTS has no `flock`), including protection against overlapping manual runs.
- Record a last-success heartbeat and add `alert-watch.sh --check` to fail clearly when the watcher has not succeeded recently.
- Auto-start the watcher from a once-per-minute `/etc/config/crontab` entry, using the existing QTS spool-sync and fallback guidance.
- Document installation, retiring the old manual watcher and its stale processes, post-reboot and post-deploy verification, and the state/health paths in the deployment and live-trading runbooks; align the alert and security docs.
- Add a shell test using the existing QNAP stub style for critical/non-critical parsing, catch-up across a failed or short read, partial records, lock contention, truncation/replacement, and the health check, and run the QNAP shell tests in CI.
- Add a tracked `AlertMail` log-shape fixture and a focused PHP test asserting the markers the watcher parser depends on, so template or log-format drift fails a test.
- Keep the seven-service production Compose stack, image packaging, and trading behavior unchanged.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `deployment`: addition of a production alert watcher that auto-starts on the NAS, catches up from a durable log position across reboots and container replacements, runs as a single instance, and exposes a health check and runbook verification.

## Impact

Affected files: new `deploy/qnap/alert-watch.sh`, its shell test and `deploy/qnap/fixtures/alert-mail.log`, `.github/workflows/ci.yml` (QNAP shell tests), `tests/Feature/AlertLogFormatTest.php`, `docs/deployment.md`, `docs/live-trading.md`, `docs/security.md`, `docs/alerts.md`, doc assertions in `tests/Unit/LiveTradingDocsTest.php` if wording changes, and the `deployment` spec delta. Production installation updates `/share/Docker/trading-bot/` and `/etc/config/crontab`, and stops the existing manual `/share/Docker/trading-bot-alert-watch.sh` processes. No Laravel application code, database schema, exchange, strategy, risk, alert inbox, email delivery, or Compose service changes; live trading remains gated as before.
