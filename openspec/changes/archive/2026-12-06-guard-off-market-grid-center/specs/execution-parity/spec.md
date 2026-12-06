# Spec Delta

## MODIFIED Requirements

### Requirement: Grid synchronization agreement

Given the same current grid state, open orders, and desired ladder, live, paper, and replay SHALL produce the same order placements and cancellations. A desired ladder that already matches the current one SHALL produce no order changes. A changed ladder SHALL cancel every open order from the replaced grid and place the new armed levels, including levels whose price is unchanged. All modes SHALL apply the same rule for an intent that is already crossed by the market at placement time.

#### Scenario: Matching ladder produces no changes

- **WHEN** the desired ladder equals the current grid and levels
- **THEN** all modes place and cancel nothing

#### Scenario: Changed ladder is reconciled

- **WHEN** the desired ladder differs from the current grid
- **THEN** all modes cancel every open order that belonged to the replaced grid and place the missing armed levels

#### Scenario: Shared levels are re-placed after replacement

- **WHEN** an order belonged to the replaced grid at a price that remains in the desired ladder
- **THEN** all modes cancel it with the replaced grid and place the new armed order for that level

#### Scenario: Crossed intents are skipped identically

- **WHEN** a desired level is already crossed by the market at placement time
- **THEN** live, paper, and replay all skip that intent, none of them places it as a marketable order, and paper and replay record no simulated fill for the skipped intent
