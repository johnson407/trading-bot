# Spec Delta

## ADDED Requirements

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

## MODIFIED Requirements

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
