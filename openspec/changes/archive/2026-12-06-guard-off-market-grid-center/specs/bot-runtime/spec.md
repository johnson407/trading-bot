# Spec Delta

## MODIFIED Requirements

### Requirement: Pause provenance

The engine SHALL persist a pause cause and its recording time in the same update that writes `status`; when the pause also sets `last_error`, that is the same update. The cause SHALL be one of a fixed set covering every engine pause. Start, stop, and successful auto-resume SHALL clear both fields. Laravel SHALL NOT write them. A cause SHALL be eligible only while its recorded time equals the bot's `updated_at`.

#### Scenario: Every engine pause records a cause

- **WHEN** the engine pauses a bot for stale tick, risk, protective exit, daily loss, kill-switch, reconciliation conflict, repeated tick failure, live-gate failure, unsupported exchange, strategy stop, off-market grid, or user action
- **THEN** the same update writes the matching cause and its recorded time with `status` and, when present, `last_error`

#### Scenario: Off-market grid pause records a cause

- **WHEN** the engine refuses to place a ladder because the configured center price is off scale from the market
- **THEN** the same update writes the `grid_off_market` cause and its recorded time with `status` and `last_error`

#### Scenario: Start and stop clear provenance

- **WHEN** a bot is started or stopped
- **THEN** the pause cause and recorded time are cleared

#### Scenario: Legacy pause has no cause

- **WHEN** a bot was paused before this change and has no recorded cause
- **THEN** it remains paused until an operator explicitly starts it

#### Scenario: Rollback cannot resurrect a stale cause

- **WHEN** an older engine image changes a paused bot's `status`, `last_error`, or `updated_at` without updating the pause provenance
- **THEN** the recorded time no longer equals `updated_at` and the new engine does not auto-resume that bot

#### Scenario: Laravel does not write provenance

- **WHEN** Laravel starts, pauses, stops, archives, restores, or edits a bot
- **THEN** it does not write the pause cause or recorded time

#### Scenario: Unknown cause is ineligible

- **WHEN** a paused bot has a cause outside the fixed set
- **THEN** the engine treats it as unknown and does not auto-resume it

### Requirement: Stale-pause auto-resume

On engine start, before stale checks, the engine SHALL auto-resume a non-archived paper bot only when status is paused, desired status is running, the exchange is paper-supported, the cause is a current stale-tick pause, and no kill-switch is pending. It SHALL grant first-tick grace, record `bot.auto_resumed`, and clear the cause, unless the off-market guard pauses the bot first. Live bots, unsupported exchanges, other causes, and bots already resumed by this process SHALL NOT resume.

#### Scenario: Stale paper pause resumes on engine start

- **WHEN** the engine starts and a non-archived paper bot on a supported exchange is paused with desired status running, a current stale-tick cause, and no pending kill-switch
- **THEN** the engine sets it running, records `bot.auto_resumed`, clears the cause, and gives it the normal first-tick grace before any stale check

#### Scenario: Live stale pause stays paused

- **WHEN** the engine starts and a live bot was stale-paused with desired status running
- **THEN** it remains paused and requires an explicit user start through the normal live gate, credential, and balance checks

#### Scenario: Unsupported paper exchange stays paused

- **WHEN** the engine starts and a stale-paused paper bot uses an exchange the Go runtime does not support for paper trading
- **THEN** it remains paused

#### Scenario: Safety pauses stay paused

- **WHEN** the engine starts and a paused bot with desired status running has a risk-limit, protective-exit, daily-loss, kill-switch, reconciliation-conflict, repeated-tick-failure, live-gate, strategy-stop, off-market-grid, or user-pause cause
- **THEN** the bot remains paused and no order is placed

#### Scenario: User pause stays paused

- **WHEN** the engine starts and a paused bot has desired status paused or stopped
- **THEN** the bot remains paused regardless of its recorded pause cause

#### Scenario: Archived bot is not resumed

- **WHEN** the engine starts and a stale-paused bot is archived
- **THEN** the bot remains paused and is excluded from auto-resume

#### Scenario: Restored bot is not started

- **WHEN** an archived stale-paused bot is restored
- **THEN** it remains stopped until an explicit user start, because archiving is limited to stopped bots and the stop transition clears provenance

#### Scenario: Unknown, null, or stale cause stays paused

- **WHEN** the engine starts and a paused bot with desired status running has no cause, an unknown cause, or a cause whose recorded time is not current
- **THEN** the bot remains paused until an operator starts it

#### Scenario: Auto-resume happens once per process

- **WHEN** a bot auto-resumed by this engine process later becomes stale again
- **THEN** it stays paused until the next engine start or an explicit user start

#### Scenario: Auto-resume is observable

- **WHEN** the engine auto-resumes a bot
- **THEN** its activity log records `bot.auto_resumed` and a structured log record identifies the bot and the stale cause

## ADDED Requirements

### Requirement: Off-market grid guard

Before any start or resume with an initialized ladder, and before the first ladder placement for uninitialized state (fresh bot or reset), the engine SHALL compare the current grid center with the latest available mark price. Outside the off-scale ratio it SHALL place no orders, pause with `grid_off_market`, cancel open orders, and record one `risk.grid_off_market` risk event. A missing or stale mark skips the start check; a running initialized ladder is not re-checked.

#### Scenario: Fresh start with an off-scale center is paused

- **WHEN** a new `BNB/BTC` bot with center price `50000` and no persisted strategy state or stored mark price is started while the first tick market price is `0.009897`
- **THEN** the engine places no orders, creates no grid rows, pauses the bot with `grid_off_market`, and records the risk event

#### Scenario: Resume with an initialized ladder is also guarded

- **WHEN** a stopped bot with an initialized ladder and an off-scale current grid center is started while its stored mark price is current
- **THEN** the engine refuses the start, places no orders, and pauses with `grid_off_market`

#### Scenario: Reconciler start is guarded

- **WHEN** desired-status reconciliation moves a stopped bot with an initialized off-scale ladder to running while the stored mark is current
- **THEN** the engine pauses it with `grid_off_market` and places no orders

#### Scenario: Startup stale-tick recovery is guarded

- **WHEN** engine startup would auto-resume a stale-paused paper bot whose initialized ladder is off scale from a fresh mark
- **THEN** the engine pauses it with `grid_off_market` instead of resuming it

#### Scenario: Uninitialized state skips the start guard

- **WHEN** a stopped bot still has an old active grid but has no persisted strategy state, and its corrected configured center is in band
- **THEN** the start succeeds and the first tick rebuilds the ladder; the old active grid center is not used for the start check

#### Scenario: Reset rebuild is guarded mid-run

- **WHEN** a running bot's strategy reset leaves no initialized state and the current center is off scale from the tick market price
- **THEN** the engine places no replacement orders and pauses with `grid_off_market`

#### Scenario: Trailing recenter does not false-pause

- **WHEN** a trailing grid is resumed after a legitimate recenter and its original config center is off scale while its active grid center is in band
- **THEN** the start guard compares the active grid center and does not pause the bot

#### Scenario: Stale stored mark skips the start guard

- **WHEN** a start or resume has no stored mark newer than the effective stale threshold
- **THEN** the start/resume guard does not run and the first-ladder guard applies when the bot's state is uninitialized

#### Scenario: In-band grid starts normally

- **WHEN** a bot is started or reset and its current center is within the off-scale ratio of the current mark price
- **THEN** the engine places the ladder normally and the guard does not pause the bot

#### Scenario: Live bot is guarded before any venue call

- **WHEN** a live bot with an off-scale center is started and the live gate allows trading
- **THEN** the engine pauses it with `grid_off_market` without sending an order to the exchange

#### Scenario: Running initialized ladder is not re-checked

- **WHEN** a bot with an initialized ladder runs while the market moves beyond the off-scale ratio from the center price
- **THEN** the guard does not pause the bot and the existing fill and risk behavior applies

#### Scenario: Missing mark skips the start/resume guard

- **WHEN** a start or resume with an initialized ladder has no positive stored mark price
- **THEN** the start/resume guard does not run and the existing behavior applies

#### Scenario: Guard does not auto-resume

- **WHEN** the engine restarts or a paused off-market bot has desired status running
- **THEN** the bot remains paused until an operator explicitly starts it
