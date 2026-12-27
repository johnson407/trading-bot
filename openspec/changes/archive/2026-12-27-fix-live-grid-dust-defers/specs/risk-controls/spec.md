# Spec Delta

## MODIFIED Requirements

### Requirement: Deduplicated invalid-order risk events

Invalid-order risk events SHALL exclude expected deferrals, including a live sell capped below venue minimums. Repeated invalid orders for the same bot during one placement attempt SHALL be recorded as at most one `risk.invalid_order` event with `orders_skipped` and a `reasons` breakdown. Repeats inside the cooldown window SHALL NOT create additional events while the bot remains running.

#### Scenario: Aggregate invalid orders in one tick

- **WHEN** several orders for one bot are skipped as invalid during the same placement attempt
- **THEN** one risk event records the total skipped count and the reasons

#### Scenario: One event carries the per-reason breakdown

- **WHEN** several skips in one attempt have different invalid-order reasons
- **THEN** the single `risk.invalid_order` event carries the total and one count per reason, with no separate event per reason

#### Scenario: Repeat inside the invalid-order cooldown is suppressed

- **WHEN** invalid orders recur on later ticks inside the cooldown window
- **THEN** no additional risk event is recorded

#### Scenario: Invalid-order cooldown expiry records a new event

- **WHEN** the cooldown window has elapsed and orders are still being skipped as invalid
- **THEN** a new aggregated risk event is recorded

#### Scenario: Failed event write allows a retry

- **WHEN** writing the aggregated invalid-order event fails
- **THEN** the cooldown reservation is released so a later attempt can record the event

#### Scenario: Expected capped-sell deferrals are excluded

- **WHEN** a live sell is skipped only because its capped quantity falls below the venue minimum amount or notional
- **THEN** the skip is not counted in `risk.invalid_order` and does not create that critical event

### Requirement: Live sell quantity bounds

A live sell SHALL be capped to the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch, floored to venue step, and skipped below minimums; unreadable venue balance defers sells without submitting a sell. A capped sell with a positive quantity skipped below venue minimums is an expected deferral recorded as throttled warning activity, not a critical invalid order; a cap that rounds to zero remains a silent deferral.

#### Scenario: Cap an oversized live sell

- **WHEN** a live sell intent exceeds the lesser of local unreserved base after fees and venue free base minus sells placed earlier in the batch
- **THEN** the submitted quantity is capped down to that bound and floored to the venue amount step instead of submitting the full intent

#### Scenario: Skip a live sell below venue minimums

- **WHEN** a capped live sell quantity is positive but falls below the venue minimum amount or notional
- **THEN** no sell is submitted, no rejected order is created, and no critical `risk.invalid_order` event is recorded

#### Scenario: Capped sell rounded to zero stays silent

- **WHEN** the available-base cap floors a live sell quantity to zero
- **THEN** no sell is submitted, no rejected order is created, no `risk.invalid_order` event is recorded, and no `order.sell_deferred` activity entry is recorded

#### Scenario: Throttle capped-sell deferral activity

- **WHEN** positive capped live sells continue to be deferred below venue minimums across ticks inside the deferral cooldown window
- **THEN** one aggregated warning `order.sell_deferred` activity entry is recorded for the window with the deferred count and reasons, and later deferrals inside the window add no additional entry

#### Scenario: Deferral cooldown expiry records a new entry

- **WHEN** the deferral cooldown window has elapsed and positive capped live sells are still deferred below venue minimums
- **THEN** a new aggregated warning `order.sell_deferred` activity entry is recorded

#### Scenario: Failed deferral activity write allows a retry

- **WHEN** writing the aggregated `order.sell_deferred` activity entry fails
- **THEN** the cooldown reservation is released so a later attempt can record the warning

#### Scenario: Uncapped sell below minimums remains invalid

- **WHEN** a live sell intent whose quantity was not reduced by the inventory cap is already below the venue minimum amount or notional
- **THEN** the skip remains an invalid order counted toward `risk.invalid_order`

#### Scenario: Unreadable venue balance defers sells

- **WHEN** the live placement pass cannot read the venue free base balance
- **THEN** no sell is submitted in that pass
