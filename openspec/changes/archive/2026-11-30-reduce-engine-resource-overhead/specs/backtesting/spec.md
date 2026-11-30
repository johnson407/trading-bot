# Spec Delta

## ADDED Requirements

### Requirement: Bounded replay candle memory

A backtest replay SHALL keep retained candle memory within the engine's configured memory budget for the maximum supported window. Where full-window retention would exceed that budget, the engine SHALL replay from bounded candle pages. It SHALL detect a gap at any page boundary, fetch the missing span through the existing recovery path, and never simulate across a gap. A cold-cache run SHALL stay within the same budget while fetching and reloading.

#### Scenario: Near-cap replay stays within the engine budget

- **WHEN** a run requests the configured maximum candle window
- **THEN** measured peak retained candle memory stays within the engine container budget and the run completes

#### Scenario: Candle pages are consumed incrementally

- **WHEN** full-window retention would exceed the budget
- **THEN** the engine holds at most one page of candles while replaying and does not load the full window

#### Scenario: Gap at a page boundary is recovered

- **WHEN** cached candles end at a page boundary and the exchange supplies the missing candles
- **THEN** the run fetches the missing span, reloads, and completes without simulating across the gap

#### Scenario: Unrecoverable gap fails

- **WHEN** the gap remains after fetching
- **THEN** the run fails with the existing historical-data gap message

#### Scenario: Empty cache fetches before replay

- **WHEN** the cache contains no candles for the range and the exchange supplies them
- **THEN** the run fetches and persists the span, then replays it without failing on an empty first page

### Requirement: Replay results are independent of replay storage

A replay SHALL produce the same metrics, fill sequence, strategy state, and equity sample positions whether candles are held in memory or read in pages. Equity sample positions SHALL continue to derive from the number of candles actually processed, including runs that end early from a risk or protective exit. Maximum drawdown SHALL be computed from the full processed equity series even when the stored curve is sampled.

#### Scenario: Full-range result matches the in-memory replay

- **WHEN** a full window is replayed from pages
- **THEN** metrics, fills, final strategy state, and every stored equity sample match the in-memory replay of the same window, including decimal string values

#### Scenario: Early exit keeps sample positions

- **WHEN** a risk or protective exit ends the replay before the final candle of the window
- **THEN** the stored equity curve uses the same sample positions as before paging, derived from the candles actually processed

#### Scenario: Drawdown uses every processed candle

- **WHEN** a replay retains only the sampled equity curve
- **THEN** reported maximum drawdown and drawdown percent still reflect the worst peak-to-trough of the full processed series
