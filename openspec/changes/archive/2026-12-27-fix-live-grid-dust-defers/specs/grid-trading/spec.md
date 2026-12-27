# Spec Delta

## MODIFIED Requirements

### Requirement: Level re-arming after fills

A filled grid level SHALL be identified and disarmed by its plan-level price, independent of venue price rounding or decimal formatting. It SHALL be re-armed only when the order at its paired adjacent price fills on the side opposite the original fill. A same-side fill at another level SHALL NOT re-arm it. Re-arming SHALL NOT create a duplicate order for a level that already has an open order.

#### Scenario: Paired opposite fill re-arms the original level

- **WHEN** a buy fills at a level and the paired sell at the adjacent higher price later fills
- **THEN** the original buy level is re-armed and may receive a new buy order

#### Scenario: Same-side fill does not re-arm the original level

- **WHEN** a second buy fills at a level above the first buy level, at the first level's paired price
- **THEN** the first buy level stays disarmed and no new buy is placed there

#### Scenario: Multiple same-side fills in one tick

- **WHEN** the live runtime fills all six buy levels in one tick before placing post-fill orders, with no base inventory
- **THEN** each filled buy places its opposite sell at its own adjacent level (50, 60, 70, 80, 90, and 110 for a center of 100 and 10 spacing), all six buy levels stay disarmed, and the next tick places no buys above the market

#### Scenario: Re-arm does not duplicate an existing order

- **WHEN** a level is re-armed while it already has an open order
- **THEN** no additional order is placed at that level

#### Scenario: Filled level stays disarmed under venue price rounding

- **WHEN** a live order fills at a venue-rounded price while the grid level price has plan precision and no open order remains at that level
- **THEN** the plan-level level stays disarmed and the next tick emits no replacement order for it

#### Scenario: Paired opposite fill re-arms under venue price rounding

- **WHEN** a disarmed level records its paired plan-level price and the opposite-side fill at that paired level arrives with a venue-rounded order price
- **THEN** the original level is re-armed

#### Scenario: Legacy rounded disarm entry is normalized before evaluation

- **WHEN** a live bot loads a persisted disarm key or paired price that equals the venue-rounded form of exactly one current plan-level price
- **THEN** the entry is rewritten to that canonical plan-level price before pending fills are applied, disarmed levels are pruned, or the strategy is evaluated on that tick; the state is persisted once even when no fill or strategy decision changes it, and subsequent ticks are idempotent

#### Scenario: Ambiguous legacy entry keeps every candidate level disarmed

- **WHEN** a persisted disarm key matches more than one current plan-level price
- **THEN** every matching plan-level price is recorded as disarmed with the original entry's side before applying fills or evaluating the strategy, and no matching level is silently re-armed

#### Scenario: Ambiguous legacy pair stays disarmed through pruning

- **WHEN** a persisted paired price matches more than one current plan-level price
- **THEN** the paired price is cleared so neither a paired fill nor ladder pruning or recentering re-arms the original level, and the entry remains disarmed until a grid rebuild or strategy reset

#### Scenario: Unmatched legacy entry is left unchanged

- **WHEN** a persisted disarm key or paired price matches no current plan-level price
- **THEN** the entry is left unchanged and no current level is mapped to it
