# Spec Delta

## MODIFIED Requirements

### Requirement: Simple grid strategy

The Simple strategy SHALL create a fixed set of levels around a center price using either arithmetic or geometric spacing, and SHALL emit an order intent for every armed level that has no open order. Placement of that intent SHALL be subject to the crossed-intent rule. A level disarmed after a fill SHALL NOT receive a new order until it is re-armed.

#### Scenario: Arithmetic spacing

- **WHEN** a Simple strategy is configured with arithmetic spacing, a center price, a level count, and a spacing amount
- **THEN** it generates equally spaced buy levels below the center and sell levels above the center

#### Scenario: Geometric spacing

- **WHEN** a Simple strategy is configured with geometric spacing and a spacing percentage
- **THEN** each successive level differs from its neighbor by the configured percentage

#### Scenario: Disarmed level is skipped

- **WHEN** a grid level is disarmed after a fill and has no open order
- **THEN** the strategy does not emit a new order for that level

#### Scenario: Crossed armed level is not placed

- **WHEN** an armed level with no open order is already crossed by the current market price
- **THEN** the strategy emits its intent and placement skips it under the crossed-intent rule

### Requirement: Dynamic grid order replenishment

The Dynamic strategy SHALL, on every tick that is not due for a spacing recalculation, retain the current spacing and emit an order intent for each armed level that has no open order. Levels with an open order SHALL be skipped, and placement SHALL be subject to the crossed-intent rule. The same replenishment SHALL restore missing orders after cancellations, rejected orders, position-limit skips, pause/resume, or a grid replacement.

#### Scenario: Replenish orders before the next recalculation

- **WHEN** a dynamic-grid tick is not due for a spacing recalculation and an armed level has no open order
- **THEN** the strategy retains the current spacing and emits an intent for that level

#### Scenario: Existing orders are not duplicated

- **WHEN** a dynamic-grid tick is not due for a spacing recalculation and an armed level already has an open order
- **THEN** the strategy does not emit another order for that level

#### Scenario: Restore orders after a grid replacement

- **WHEN** a grid replacement cancels the open orders and the new ladder shares levels with the replaced ladder
- **THEN** the next evaluation emits intents for those shared armed levels instead of leaving them empty

#### Scenario: Disarmed levels remain skipped

- **WHEN** a dynamic-grid level is disarmed after a fill and has no open order
- **THEN** replenishment does not emit a new order for that level until it is re-armed

#### Scenario: Crossed replenishment intent is skipped

- **WHEN** a replenishment intent is already crossed by the current market price
- **THEN** placement skips it under the crossed-intent rule

### Requirement: Initial evaluation of a new bot

When a running bot has no persisted strategy state, the engine SHALL evaluate its first tick through the strategy's normal tick path so initialization and initial order generation happen in the same decision. The engine SHALL NOT pre-initialize new state in a way that suppresses the strategy's first-tick order intents; placement of those intents SHALL remain subject to the off-market and crossed-intent guards.

#### Scenario: New bot places its initial ladder

- **WHEN** a running bot with new strategy state is evaluated for the first time
- **THEN** its strategy initializes and emits the initial order intents during that tick

#### Scenario: Dynamic grid first tick

- **WHEN** a new `dynamic-grid` bot is evaluated for the first time
- **THEN** it emits its initial ladder without waiting for `recalculation_interval_seconds`

#### Scenario: Existing state is not reinitialized

- **WHEN** a bot with persisted strategy state is evaluated
- **THEN** the engine uses the existing tick path and does not reinitialize the strategy

#### Scenario: Off-market first ladder is paused before placement

- **WHEN** a new bot's first-tick intents come from an off-scale center
- **THEN** the engine emits the intents through the normal path but pauses before persisting state, grid rows, or orders under the off-market guard
