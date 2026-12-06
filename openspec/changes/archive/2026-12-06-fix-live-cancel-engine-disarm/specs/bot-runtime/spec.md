# Spec Delta

## ADDED Requirements

### Requirement: Operator order cancellation is engine-owned

A user single-order cancellation for a paper or live bot SHALL be published as `order.cancel`. Laravel SHALL NOT call the exchange for a single-order cancellation, except for the kill-switch or stop emergency. The engine SHALL cancel the order. For paper it SHALL mark it canceled, record an operator cancellation, and, when a level exists, set the operator-disarm marker. For live it SHALL do so only when the venue confirms the cancellation, preserving a fill that raced the cancel.

#### Scenario: Live dashboard cancellation is queued to the engine

- **WHEN** a user cancels an open live grid order from the dashboard
- **THEN** one `order.cancel` command is published and Laravel does not call the exchange

#### Scenario: Paper dashboard cancellation remains engine-owned

- **WHEN** a user cancels an open paper grid order from the dashboard
- **THEN** one `order.cancel` command is published and the order remains unchanged until the engine processes it

#### Scenario: Engine confirms the live cancellation

- **WHEN** the engine consumes `order.cancel` for an open live order and the exchange confirms the cancel
- **THEN** it marks the local order canceled, records an operator cancellation, and sets the operator-disarm marker on the order's grid level

#### Scenario: Exchange cancellation is not confirmed

- **WHEN** the engine's live cancel attempt does not confirm cancellation because the order is still open or the venue returns an error
- **THEN** the engine does not add a canceled status or operator marker, preserves any exchange snapshot or fill already applied, records the failure, and returns an error so the command can be retried

#### Scenario: Duplicate or terminal cancellation is idempotent

- **WHEN** the engine receives `order.cancel` for an order that is already filled or canceled
- **THEN** it makes no change and does not cancel the order again
