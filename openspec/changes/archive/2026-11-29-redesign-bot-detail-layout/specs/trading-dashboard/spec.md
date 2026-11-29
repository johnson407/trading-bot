# Spec Delta

## ADDED Requirements

### Requirement: Bot detail composition

The bot detail page SHALL lead with open orders and treat the grid ladder as secondary. The header SHALL carry identity, status, desired status, and controls; a flat strip SHALL show P&L, fees, and base inventory. Monitoring bands SHALL place orders ahead of a bounded ladder, settings SHALL follow, and the backtest comparison SHALL be last and collapsed.

#### Scenario: Desktop composition

- **WHEN** the owner opens a bot detail page on a desktop-width screen
- **THEN** open orders appear before the grid ladder, the ladder is the narrower bounded card, and fills and inventory remain visible without expanding the ladder

#### Scenario: Narrow-screen composition

- **WHEN** the owner opens the same page on a narrow screen
- **THEN** the sections stack in reading order: header, summary strip, open orders, inventory, fills, ladder, settings, and comparison

#### Scenario: Ladder stays secondary

- **WHEN** the grid ladder contains more levels than fit in its card
- **THEN** the ladder scrolls inside a bounded region while open orders keep their position and width

#### Scenario: Monitoring cards keep empty states

- **WHEN** a bot has no open orders, no fills, or no active grid
- **THEN** the affected card shows `No open orders.`, `No fills yet.`, or `No active grid yet.` and does not reserve a fixed empty height

#### Scenario: Open-order count matches the table

- **WHEN** the open-orders card renders
- **THEN** its count reflects the open orders currently shown, including zero

## MODIFIED Requirements

### Requirement: Backtest comparison on bot detail

When a bot has a source backtest run, its detail page SHALL show a collapsed comparison disclosure whose summary carries the comparison title and modified-since-creation indicator. Expanding it SHALL reveal source and paper net P&L, percentage returns, fees, fills, deltas, source and current capital, and the caveat. The disclosure SHALL be the final page band.

#### Scenario: Comparison starts collapsed

- **WHEN** the owner views a bot with a source backtest run
- **THEN** the comparison summary is visible, its detail is collapsed, and expanding it reveals the comparison

#### Scenario: Comparison shows both result sets

- **WHEN** the owner expands the comparison
- **THEN** the page shows the source run and the source and paper net P&L, return percentage, fees, and fill counts

#### Scenario: Return units are percentages

- **WHEN** both the paper and backtest returns are five percent
- **THEN** the return delta is zero percentage points, not a mixed-unit value

#### Scenario: Modified source settings are indicated

- **WHEN** the bot's capital, fee, strategy configuration, or protective exits differ from the source snapshot
- **THEN** the summary shows a modified-since-creation indicator and the expanded view displays both source and current capital

#### Scenario: Zero capital is handled safely

- **WHEN** the paper or source capital is zero
- **THEN** the affected return is null and the comparison does not divide by zero

#### Scenario: Missing source metrics are handled

- **WHEN** the source run has null or empty metrics
- **THEN** the comparison shows an unavailable value rather than a fabricated number

#### Scenario: No paper fills are handled

- **WHEN** the paper bot has no fills yet
- **THEN** the comparison shows zero fills and does not error

### Requirement: Comparison refresh and source absence

The comparison SHALL include a caveat about differing periods, execution, risk limits, and edits inside the expanded disclosure, refresh with the bot's five-second polling without collapsing an expanded disclosure, and SHALL not render when the source link is absent.

#### Scenario: Caveat is shown

- **WHEN** the owner expands the comparison
- **THEN** it states that periods, close-only backtest fills, live paper data, current risk limits, and post-creation edits can differ

#### Scenario: No source means no comparison

- **WHEN** the bot has no source backtest run
- **THEN** the comparison section is not shown

#### Scenario: Deleted source removes the comparison

- **WHEN** the source backtest run has been deleted
- **THEN** the link is cleared and the comparison section is not shown, while the bot remains usable

#### Scenario: Comparison refreshes with the bot

- **WHEN** the bot detail page refreshes
- **THEN** the paper values in the comparison refresh with the existing five-second polling

#### Scenario: Expanded comparison stays open

- **WHEN** the comparison is expanded and the five-second page poll completes
- **THEN** the disclosure remains expanded while its values update
