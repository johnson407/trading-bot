# Tasks

## 1. Watcher script, parser contract, and shell tests

- [x] 1.1 Add `deploy/qnap/alert-watch.sh` as a POSIX `sh` script with script-relative defaults, the same Container Station Docker PATH discovery as `deploy.sh`, `COMPOSE_FILE=${COMPOSE_FILE:-$SCRIPT_DIR/docker-compose.prod.yml}`, `STATE_DIR`/`OUT` overrides for tests, a `mkdir`/PID single-instance lock with stale-lock cleanup, and `--check` health-check mode; verify `sh -n deploy/qnap/alert-watch.sh` passes and a shell case with a PATH containing only the stub `docker` directory succeeds.
- [x] 1.2 Add the tracked `deploy/qnap/fixtures/alert-mail.log` fixture and implement the durable byte-offset catch-up path: snapshot inode/size through `docker compose -f "$COMPOSE_FILE" exec -T app`, baseline on first run only when the log can be read, read only the delta up to the snapshot size, preserve the documented critical `AlertMail` awk parser and `ALERT_MAIL Subject: ...` UTC append-time output, leave state unchanged on read failure or a short/truncated read, reset on truncation/inode change, and hold incomplete records for the next run; verify each behavior with the shell test from 1.3.
- [x] 1.3 Add `deploy/qnap/test-alert-watch.sh` with a stub `docker` and fixture application log; cover critical vs non-critical mail, catch-up after a failed read/container replacement, short/truncated read retry, partial critical email across runs, first-run baseline and failed baseline, truncation/inode reset, lock contention/stale lock, fresh/missing/stale health checks, and the stub assertion that the watcher invokes `-f docker-compose.prod.yml exec -T app`; verify `sh deploy/qnap/test-alert-watch.sh` exits zero.
- [x] 1.4 Confirm the watcher script never requires host access to the `app-storage` volume and makes no Compose or Laravel application changes; verify `git status`/`git diff` contains no `docker-compose.prod.yml` changes and the script's only Compose invocation is `docker compose -f "$COMPOSE_FILE" exec -T app ...` with `COMPOSE_FILE` defaulting to `docker-compose.prod.yml` beside the script.
- [x] 1.5 Add `tests/Feature/AlertLogFormatTest.php` that renders a critical `AlertMail` and asserts the markers the shell parser relies on (`From:`/`Subject:` header shape, the `critical alert` body marker, and trailing `</html>`) and that the tracked fixture matches the rendered shape; verify the focused test and `AlertDeliveryTest` pass.
- [x] 1.6 Wire the QNAP shell tests into `.github/workflows/ci.yml` after `Run tests` (`mkdir -p /tmp/opencode`, then `sh deploy/qnap/test.sh` and `sh deploy/qnap/test-alert-watch.sh`); verify both commands pass locally and the workflow YAML parses.

## 2. Runbooks and documentation alignment

- [x] 2.1 Update `docs/deployment.md` to document the tracked watcher install path `/share/Docker/trading-bot/alert-watch.sh`, state/heartbeat/lock and alerts-log paths, first-run baseline with `.alert-watch-state` confirmation, retiring the old `/share/Docker/trading-bot-alert-watch.sh` loop, the `sudo ./alert-watch.sh --check` health check, the `* * * * *` `/etc/config/crontab` entry with `/tmp/cron/crontabs/admin` sync, post-reboot/post-deploy verification, and troubleshooting entries; verify documented commands match the script's actual options and paths.
- [x] 2.2 Update `docs/live-trading.md`, `docs/security.md`, and `docs/alerts.md` to describe the managed catch-up watcher and its health check while preserving the `MAIL_MAILER=log` log-watcher channel wording; verify the existing `docs/live-trading.md` checklist items and hard-reset record row still describe the watcher accurately.
- [x] 2.3 Adjust or extend `tests/Unit/LiveTradingDocsTest.php` if needed for changed runbook wording and verify it passes alongside the deployment docs assertions.

## 3. Verification

- [x] 3.1 Run `sh -n deploy/qnap/alert-watch.sh`, `sh deploy/qnap/test-alert-watch.sh`, and the existing `sh deploy/qnap/test.sh`; verify all pass.
- [x] 3.2 Run `tests/Feature/AlertLogFormatTest.php`, `tests/Feature/AlertDeliveryTest.php`, `tests/Unit/LiveTradingDocsTest.php`, and `tests/Feature/ProductionComposeTest.php` in the project test environment (or the full PHP suite as appropriate); verify they pass and the production compose service list remains seven services.
- [x] 3.3 Review the runbook end to end for the NAS migration steps (stop old processes, install script, baseline, cron/spool, health check) and verify no secrets or host-only paths were added to application code.

## 4. NAS installation and post-install verification

- [ ] 4.1 Stop the old `/share/Docker/trading-bot-alert-watch.sh` processes and confirm none remain (`ps w | grep '[t]rading-bot-alert-watch.sh'` shows none); verify no old watcher process is running.
- [ ] 4.2 Copy `deploy/qnap/alert-watch.sh` to `/share/Docker/trading-bot/alert-watch.sh`, `chmod 755`, and run it once with the app container healthy as the cron/poll identity to baseline; verify `.alert-watch-state` exists and `/share/Docker/trading-bot-alerts.log` is unchanged.
- [ ] 4.3 Add `* * * * * cd /share/Docker/trading-bot && ./alert-watch.sh >/dev/null 2>&1` to `/etc/config/crontab`, sync `/tmp/cron/crontabs/admin`, restart cron, wait one minute, and verify `sudo ./alert-watch.sh --check` exits zero and the heartbeat advances.
- [ ] 4.4 In an approved maintenance window, reboot the NAS or replace the `app` container; verify `--check` passes afterward and that a critical alert logged during the outage is appended once to `/share/Docker/trading-bot-alerts.log`.

## Workflow follow-up

- Install the tracked watcher on the NAS once an account with write access to `/etc/config/crontab` and `/tmp/cron/crontabs/admin` (or the QTS scheduled-task UI) is available; stop the old manual watcher and enable the cron entry together.
- Archive the change after review and production verification.
