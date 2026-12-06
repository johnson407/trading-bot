# Spec Delta

## ADDED Requirements

### Requirement: Operator-disarmed level remains unplaced

Notwithstanding per-level placement, a grid level carrying the operator-disarm marker SHALL NOT receive a replacement order on later ticks until the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset. Pause, stop, kill-switch, reconcile cleanup, strategy, grid-replacement, and exchange-side cancellations SHALL NOT set the marker.

#### Scenario: Next tick does not replace the canceled order

- **WHEN** an operator cancels a resting grid order and the bot ticks again
- **THEN** no new order is placed at that grid level

#### Scenario: Repeated ticks keep the level unplaced

- **WHEN** several ticks run after the operator cancellation
- **THEN** the level remains operator-disarmed and no replacement order is created

#### Scenario: Non-operator cancellations do not disarm the level

- **WHEN** a pause, stop, kill switch, reconcile cleanup, strategy cancel, grid replacement, or exchange-side cancellation cancels a grid order
- **THEN** the operator-disarm marker is not set and normal placement may replace the order on a later tick

#### Scenario: Plain stop and start preserves the operator cancel

- **WHEN** a bot with an operator-disarmed level is stopped and started without a grid rebuild, a running-paper reconcile, or a strategy reset
- **THEN** the level remains operator-disarmed and receives no replacement order

#### Scenario: Paired fill does not override an operator cancel

- **WHEN** a fill at a level paired with an operator-canceled level would otherwise re-arm a level carrying the operator marker
- **THEN** the marker still prevents placement until the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset

#### Scenario: Rebuild, paper reconcile, or reset re-arms the level

- **WHEN** the grid is rebuilt, a paper bot is reconciled through the running-paper configuration reconcile, or the strategy state is reset
- **THEN** the operator-disarm marker is cleared and the new or existing ladder SHALL be able to place an order at the corresponding price again

#### Scenario: Live order sync does not re-arm the level

- **WHEN** a live bot reconnects or the engine restarts and synchronizes open orders
- **THEN** the operator-disarm marker remains set and no replacement order is created

#### Scenario: Operator cancels a take-profit sell

- **WHEN** an operator cancels the sell placed after a buy fill
- **THEN** the buy level stays disarmed, the canceled sell level remains operator-disarmed, inventory is not auto-sold, and the operator must rebuild or reset the grid (paper bots may instead reconcile) to offer that exit again
