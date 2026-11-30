# Spec Delta

## ADDED Requirements

### Requirement: Bounded scheduler database reads

The engine SHALL obtain its per-pass scheduler inputs with a fixed number of consolidated database reads that does not grow with the number of bots: reconcile candidates in one read before reconciliation, and stopped bots with open orders, running bots, due bots, live bot ids, and feed symbols in one read after reconciliation. An idle engine with no bots SHALL NOT issue one read per scheduler concern.

#### Scenario: Idle engine with zero bots

- **WHEN** the scheduler runs a pass and no bots exist
- **THEN** it issues two consolidated reads, one before and one after reconciliation, instead of a separate read per concern

#### Scenario: Scheduler-input reads have a fixed bound

- **WHEN** many bots exist
- **THEN** the number of scheduler-input reads per pass stays at two, independent of bot count, excluding per-bot live order reconciliation

#### Scenario: Feed symbols reuse the post-reconcile read

- **WHEN** the market feed is configured and the scheduler is running
- **THEN** subscription symbols are refreshed from the post-reconcile read without an additional periodic database query

#### Scenario: Reconciliation result is visible to dispatch in the same pass

- **WHEN** reconciliation changes a bot's status to running during a pass
- **THEN** the post-reconcile read observes the new status and the same pass can schedule that bot
