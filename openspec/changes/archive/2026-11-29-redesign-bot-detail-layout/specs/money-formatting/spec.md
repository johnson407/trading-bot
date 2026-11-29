# Spec Delta

## ADDED Requirements

### Requirement: Quantities omit insignificant trailing zeroes

Base-asset quantities on the bot detail page SHALL remove insignificant trailing zeroes from stored decimal strings without rounding or limiting significant digits. A displayed quantity SHALL remain distinguishable from zero and from nearby quantities. The rule SHALL apply to base inventory, open-order quantities, and fill quantities; other quantity surfaces are follow-ups.

#### Scenario: Trim a padded quantity

- **WHEN** a stored quantity is `0.010000000000000000`
- **THEN** the interface shows `0.01`

#### Scenario: Trim a whole quantity

- **WHEN** a stored quantity is `1.0000000000000000`
- **THEN** the interface shows `1`

#### Scenario: Keep a small quantity

- **WHEN** a stored quantity is `0.00000001`
- **THEN** the interface shows `0.00000001` and does not round it to zero

#### Scenario: Keep meaningful fractional precision

- **WHEN** a stored quantity is `0.0026666666666667`
- **THEN** the interface keeps every significant digit and does not shorten it to two decimals

#### Scenario: Zero never becomes negative zero

- **WHEN** a stored quantity is zero, including a signed zero such as `-0.0000000000000000`
- **THEN** the interface shows `0`

#### Scenario: Apply across quantity surfaces

- **WHEN** the same stored quantity appears in base inventory, an open order, and a fill
- **THEN** all three surfaces show the same trimmed value
