# Design

## Context

See `proposal.md` for motivation. The production watcher currently runs only when manually started with `setsid` from `/share/Docker/trading-bot-alert-watch.sh`. That script loops on `docker compose -f docker-compose.prod.yml exec -T app ... tail -n 0 -F storage/logs/laravel.log`, pipes the stream through `awk` to extract critical `AlertMail` entries, and appends `ALERT_MAIL Subject: ...` lines with a UTC timestamp to `/share/Docker/trading-bot-alerts.log`.

Constraints observed on the production QTS host:

- The `app-storage` volume mountpoint is not readable by `johnson-admin` on the host, so the watcher must read through `docker compose -f "$COMPOSE_FILE" exec -T app`.
- The host has `stat`, `tail`, `awk`, and `sed`, but no `flock`, `python3`, or `perl`.
- Container Station's Docker binary is outside the non-interactive cron `PATH`; `deploy.sh` locates it under `/share/CACHEDEV2_DATA/.qpkg/container-station/bin`, `/usr/local/bin`, or `/usr/bin`.
- The production Compose file is `docker-compose.prod.yml`, not a default Compose filename; every invocation must name it with `-f`.
- `docker compose -f "$COMPOSE_FILE" exec -T app` works as `johnson-admin`; inside the app container `stat -c '%i %s'` and `tail -c` are available.
- Laravel writes `AlertMail` output to `storage/logs/laravel.log` through the `single` log channel. A critical alert email is a log record starting with `[YYYY-MM-DD HH:MM:SS] production.DEBUG: From:`, containing `Subject: ...` and the `critical alert` marker in the HTML body, and ending with `</html>`.
- The QTS cron mechanism in `/etc/config/crontab` is the existing auto-start precedent for `deploy.sh`; the active spool is `/tmp/cron/crontabs/admin` and may need the documented copy/restart step.
- The seven-service production Compose contract and `ProductionComposeTest` must remain intact.

## Goals / Non-Goals

**Goals:**

- Catch up every minute from a durable host-side position so alerts logged while the `app` container is replaced are delivered later instead of dropped.
- Auto-start on the NAS after reboots through the existing cron mechanism, with a single instance and a quick health check.
- Preserve the existing `/share/Docker/trading-bot-alerts.log` append format and notification path.
- Keep the watcher POSIX `sh`, track the parser contract and fixtures, and test with the existing QNAP stub style.

**Non-Goals:**

- Changing the Laravel alert/email implementation, mailbox configuration, or the in-app inbox.
- Adding or changing Compose services, images, or deployment health gating.
- Backfilling historical alerts that were missed before installation.
- Providing sub-minute notification latency or a persistent host daemon.
- Changing `deploy.sh` scheduling or the deployment pin/hold/rollback flow.

## Decisions

### Once-per-minute host cron catch-up instead of a stream or Compose service

The watcher runs as a short-lived script from a `* * * * *` cron entry. `alert-watch.sh` locates Docker with the same fallback list as `deploy.sh` before any Compose call and sets `COMPOSE_FILE=${COMPOSE_FILE:-$SCRIPT_DIR/docker-compose.prod.yml}`. Each run snapshots the application log size through `docker compose -f "$COMPOSE_FILE" exec -T app`, reads only bytes after the saved offset, parses critical `AlertMail` records, appends matching lines, and exits. This removes the long-lived `exec` stream whose death causes the deploy gap, needs no supervision daemon, and keeps the seven-service Compose contract. The trade-off is up to 60 seconds of notification latency and a short `docker compose -f "$COMPOSE_FILE" exec -T app` call each minute. A persistent daemon was rejected as more moving parts; an eighth Compose service was rejected because it changes the deployment contract and health-gating tests.

### Durable position and state files

State and the alert-log path live beside the script (overridable with `STATE_DIR` and `OUT` for tests), matching `deploy.sh` conventions:

- `.alert-watch-state`: the last processed application-log file identity (inode) and byte offset, written atomically via a temporary file and rename after a successful run.
- `.alert-watch-heartbeat`: last successful run time and optionally last attempt/error details for diagnostics.
- `.alert-watch.lock/`: a `mkdir` lock directory containing the owner PID, with stale-PID cleanup on the next run. `flock` is unavailable on QTS, so this follows the proven `deploy.sh` fallback.

A missing state file baselines the watcher at the current log end without replaying history only when the application log can be read; if the baseline read fails, no state is written and the runbook requires the operator to retry the baseline against a healthy app container and confirm `.alert-watch-state` exists before enabling the cron entry. An existing state file that cannot be parsed is a hard error: the watcher exits non-zero without advancing state or heartbeat, and the operator must explicitly remove the state file to re-baseline. On each run the script reads the current inode and size:

- Different inode or size smaller than the saved offset means truncation/rotation; reset the position to zero for the new file.
- Size equal to the saved offset means nothing new; update the heartbeat.
- Otherwise read exactly the delta up to the snapshot size. Treat a non-zero exit, a short read (fewer bytes than the snapshot delta), or an unexpected byte count as a failed read: leave state and heartbeat success untouched so the next run retries from the same offset. This also covers container replacement.

Output is appended before advancing the state file, preferring at-least-once delivery over loss if a run is interrupted between the two writes. The lock prevents concurrent duplicate runs, which is the duplication issue reported in production.

### Complete-record handling and parser contract

The existing `awk` state machine is preserved so the output contract remains `ALERT_MAIL Subject: ...`:

```awk
function flush() { if (inmail && crit) print "ALERT_MAIL " subj; inmail = 0 }
/^\[[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9] / {
  if (inmail) flush()
  inmail = ($0 ~ /production\.DEBUG: From:/)
  subj = ""
  crit = 0
}
inmail {
  if ($0 ~ /^Subject: /) subj = $0
  if ($0 ~ /critical alert/) crit = 1
  if ($0 ~ /<\/html>/) flush()
}
END { flush() }
```

The emitted line is `printf "%s %s\n" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$line" >> "$OUT"`, so the timestamp prefix is the UTC time of the append, matching the old watcher; a caught-up alert is stamped when delivered, not when logged. Output appends to `/share/Docker/trading-bot-alerts.log`.

To avoid consuming a partially written record, the offset advances only through complete records: a file snapshot ending mid-line leaves that line unconsumed, and an in-progress `AlertMail` record without its `</html>` terminator (or before the next header) is held for the next run. A test fixture splits a critical email across two snapshots to prove the alert is emitted once after completion.

The parser contract is tracked in `deploy/qnap/fixtures/alert-mail.log`, exercised by the shell test, and guarded by `tests/Feature/AlertLogFormatTest.php`, which sends a critical `AlertMail` through Laravel's `log` mail transport with the `production` log channel name and asserts the emitted `[timestamp] production.DEBUG: From:` record, `Subject:`, `critical alert` body marker, `</html>`, and the fixture's shape. A future mail-template or log-format change then fails a test rather than silently breaking the alert channel.

### Health check and runbook

`alert-watch.sh --check` reads the heartbeat and exits non-zero with a clear message when no successful run is recent (default threshold 180 seconds, three missed one-minute runs). Successful runs write the heartbeat even when there are no new bytes; a run that fails to read the application log does not refresh it. Manual commands use the same `sudo`/poll identity as `deploy.sh` because cron-created state files may be root-owned.

The deployment runbook documents:

- copying `deploy/qnap/alert-watch.sh` to `/share/Docker/trading-bot/alert-watch.sh` and running it once to baseline, retrying until `.alert-watch-state` exists;
- stopping and retiring the old `/share/Docker/trading-bot-alert-watch.sh` manual loop and its stale processes before enabling the cron entry;
- installing the cron line `* * * * * cd /share/Docker/trading-bot && ./alert-watch.sh >/dev/null 2>&1`, syncing `/tmp/cron/crontabs/admin`, and confirming the entry survives reboot;
- verifying `sudo ./alert-watch.sh --check` and the alerts log after reboots and deployments, using the poll/root identity because cron-owned state files may be root-owned.

`docs/live-trading.md`, `docs/security.md`, and `docs/alerts.md` are updated to describe the managed watcher and health check while keeping the existing log-as-alert-channel wording and the assertions in `LiveTradingDocsTest` valid.

### Testing

Add `deploy/qnap/test-alert-watch.sh` in the style of `deploy/qnap/test.sh`: a stub `docker` in `PATH` emulates the `compose -f docker-compose.prod.yml exec` stat/read commands against a temporary fixture log, with `STATE_DIR` and `OUT` overrides, and records the `-f docker-compose.prod.yml exec -T app` invocation. Cases cover:

- critical `AlertMail` extracted with the existing output format; non-critical verification mail ignored;
- a critical alert logged while the container read fails is delivered on the next successful run (catch-up, no gap);
- a truncated/short read is treated as a failed read and retried without advancing the offset;
- a partially written critical email is held and emitted once after completion;
- first run baselines at EOF and emits no history; a failed baseline leaves state absent;
- truncation/inode replacement resets safely;
- lock contention skips the overlapping run; stale lock is cleared;
- `--check` passes on a fresh heartbeat and fails on missing/stale heartbeat;
- a PATH containing only the stub `docker` directory still finds and runs the watcher's Compose call.

The PHP test `tests/Feature/AlertLogFormatTest.php` verifies the actual `log` mailer record markers, rendered critical `AlertMail` markers, and tracked fixture shape. `.github/workflows/ci.yml` runs both `sh deploy/qnap/test.sh` and `sh deploy/qnap/test-alert-watch.sh` after the PHP suite (creating `/tmp/opencode` for the existing test's temp directory). The script is also validated with `sh -n`.

## Risks / Trade-offs

- **Up to 60 seconds of alert latency** → accepted for a once-per-minute scheduled catch-up; the bot safety actions still happen immediately and critical alerts remain recorded in the inbox.
- **Cron spool drift on QTS** → document the `/tmp/cron/crontabs/admin` sync and verification, consistent with `deploy.sh`; the health check makes a missing run visible.
- **Crash between append and state write** → at-least-once delivery can duplicate one line; single-instance lock prevents normal duplicate runs, and missing an alert is treated as worse than a rare repeated line.
- **Log format or parser drift** → the PHP marker test and tracked fixture fail if the `AlertMail` template or `MAIL_MAILER=log` record shape drifts; keep the fixture aligned when format changes.
- **Host volume permissions** → read only through `docker compose -f "$COMPOSE_FILE" exec -T app`, never by exposing the named-volume host path.
- **Old manual instances still running** → migration step kills them before the cron entry is enabled; the runbook verification checks the health check and tests that no duplicate lines are appended.
- **Failed baseline at install** → the runbook verifies `.alert-watch-state` exists before enabling cron, so the first scheduled run does not baseline away alerts logged in between.

## Migration Plan

1. Add the tracked `deploy/qnap/alert-watch.sh`, shell test, `AlertMail` fixture, and PHP marker test; wire the QNAP shell tests into CI, and update docs/tests in the change worktree.
2. Verify locally with `sh -n deploy/qnap/alert-watch.sh`, `sh deploy/qnap/test-alert-watch.sh`, `sh deploy/qnap/test.sh`, the focused PHP tests, and the existing PHP/docs tests.
3. On the NAS, stop the existing manual watcher processes, copy `alert-watch.sh` to `/share/Docker/trading-bot/alert-watch.sh`, make it executable, and run it once against a healthy app container to establish the baseline; confirm `.alert-watch-state` exists and the alerts log is unchanged.
4. Add the once-per-minute cron entry to `/etc/config/crontab` (with the documented spool sync), wait for a heartbeat, and run `sudo ./alert-watch.sh --check`.
5. Verify that `/share/Docker/trading-bot-alerts.log` keeps its existing lines and appends a new `ALERT_MAIL` line when a critical alert is logged (including after an app container replacement).

Rollback: stop the cron entry, restore the old manual watcher if needed, and leave the existing alerts log and historical lines untouched; state files can be removed safely.

## Open Questions

None.
