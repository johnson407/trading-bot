# Design

## Context

See `proposal.md` for the `BNB/BTC` failure. The create flow currently splits symbol-aware logic across two layers:

- `resources/js/Support/botSetup.js` re-anchors center, arithmetic spacing, distances, and order quantity on symbol change.
- `resources/js/Support/accountSnapshot.js` re-denominates only the live balance prefill.
- `app/Domain/Grid/PresetResolver.php` derives order quantity from capital and center for quick setup.
- `app/Http/Requests/StoreBotRequest.php` and `PreviewBotRequest.php` validate capital only as a positive decimal.
- `engine/internal/plan/plan.go` rounds level prices and quantities to market precision and checks minimum amount and notional, but not duplicates after rounding.
- `MarketData` already carries `last`, `pricePrecision`, `amountPrecision`, `minAmount`, and `minNotional`, so no new exchange call is needed.
- Risk limits are quote-denominated and remain unchanged by this design.

## Goals / Non-Goals

**Goals:**

- Make the create form's capital default and validation depend on the selected symbol's quote asset, price, and exchange minimums.
- Prevent any quote-denominated value from crossing a quote-asset change.
- Make every asset-bearing label identify the asset derived from the symbol.
- Re-anchor on exchange change as well as symbol change.
- Reject distances and ladders that cannot be represented at the symbol's price precision.

**Non-Goals:**

- Changing risk-limit defaults or making them asset-normalized.
- Changing edit capital-fill behavior. Existing bots and backtest capital are unchanged. Edit previews skip the create-only capital and precision gates so they match `UpdateBotRequest`; create preview and create save remain aligned. Engine runtime order admission remains unchanged.
- Adding exchange tick/step data to the public market-data response.
- Redefining preset behavior. Presets stay symbol-agnostic.

## Decisions

### 1. One capital policy, with a mirrored browser helper

Add `App\Domain\Grid\SetupCapital` returning a `SetupCapitalPlan` value object:

```
quote          BTC
minimum        0.00075          (nullable when market data is missing or not positive)
default        0.0009375        (nullable when no default can be derived)
utilization    '0.8'
buffer         '1.25'
```

The policy reads:

- `config/bot_setup.php` for `quote_capital_defaults` (`USDT`, `USDC`, `USD`, `FDUSD`, `BUSD`, `DAI`, `TUSD` default to `1000`), `viability_buffer` (decimal string `'1.25'`), and `default_utilization` (decimal string `'0.8'`, used only when a preset omits `utilization`, mirroring `PresetResolver`), matching `config/bot_presets.php` so `Decimal::of()` never receives a float.
- `PresetResolver` for a quick-setup preset's utilization.
- `Symbol::quote` for the quote asset, failing closed on an invalid symbol.

Minimum formulas:

```
quick setup:
  minimum = levels_per_side
          x max(min_notional, center_price x min_amount)
          / preset_utilization

advanced setup:
  minimum = levels_per_side
          x max(min_notional, order_quantity x center_price)
```

Quick setup uses the preset utilization because the preset derives order quantity from capital. Advanced setup uses the submitted order quantity because the user owns that field; the minimum funds that submitted order size and the exchange minimum notional, but does not raise the order size to the minimum amount. An order size below the exchange minimum amount remains an `order_quantity` rejection. Preset-derived absolute distances, such as the trailing preset's distance, are truncated to the resolved market price precision before validation; they are server-derived rather than user-submitted.

If market data is missing, or the computed minimum is not positive (the venue reported no usable minimum amount or minimum notional), `minimum` is null and the check is skipped. A configured stablecoin quote still uses its configured default; a quote without one derives no default, so the field stays empty and the user must supply a value.

Default selection:

```
if quote has a configured default:
    default = max(configured_default, minimum or 0)
else:
    default = minimum x viability_buffer when minimum is not null, otherwise null
```

A stablecoin quote intentionally does not apply the buffer: its configured amount is the economic default, and `max` only raises it when the venue floor is higher. The buffer applies to quotes with no configured default.

The browser mirrors this in `resources/js/Support/setupCapital.js` using the same BigInt decimal style as `botSetup.js`. The helper receives the selected preset's utilization rather than hardcoding `0.8`. The browser needs it for immediate display; the PHP policy is authoritative for preview and save. Both get identical fixture values in their unit tests so the two implementations cannot drift silently.

Alternative considered: extend `bots.market-data` with capital inputs and let the server compute the default. Rejected because the default also depends on the center price, which the user can edit after the fetch; recomputing on each center edit would add network traffic and latency.

### 2. Explicit capital state instead of a single `touched` flag

Replace `capitalTouched` and the bare `paperCapital` string with:

```
capitalMode:   'auto' | 'typed' | 'required' | 'source'
capitalQuote:  string | null      // quote asset the current amount belongs to
capitalAutoDerived: boolean       // policy-supplied; may re-derive when an input changes
paperCapital:  { quote, amount, mode, autoDerived } | null
```

Transitions:

| Event | Quote unchanged | Quote changed |
|---|---|---|
| Mount | `auto`, quote from symbol | n/a |
| Symbol or exchange change, `auto` | keep amount | clear, stay `auto` until market arrives |
| Symbol or exchange change, `typed` | keep amount | clear, set `required`, show quote and minimum |
| Market arrives, `auto`, field empty | apply policy default | apply policy default or `required` if null |
| Market arrives, `auto`, amount retained | keep the amount; show the new floor | n/a (cleared on quote change) |
| User input | `typed` | `typed` |
| Live prefill available | apply when mode is `auto` or `required` | same |
| Paper mode restored | restore only when `paperCapital.quote` matches | use policy default |
| Source-backed | `source`, amount from snapshot | symbol is locked |

A retained amount below the new floor is not rewritten; preview and save reject it on `capital_allocation` with the required minimum.

An auto-derived amount is re-derived only when a default input changes: preset, level count, order size, or center price. A same-quote symbol or exchange change and a plain market refresh retain it.

The quote change is processed synchronously in the symbol watcher so the old amount never remains visible while the market request is in flight. The default is applied after the market response because it needs min amount and min notional.

This also fixes the existing paper/live round trip: `paperCapital` is only restored when its quote matches the current symbol, so a USDT amount cannot return as BTC.

### 3. Server-side validation before engine evaluation

`StoreBotRequest::withValidator` resolves the plan request once, computes `SetupCapitalPlan`, and adds a `capital_allocation` error when the submitted capital is below the floor. It then sends the same resolved request to the engine. Source-backed requests skip the capital policy because their capital is snapshot-derived.

`BotController::preview` computes the same plan and appends a `plan.minimum_capital` error on field `capital_allocation` to the returned plan when capital is below the floor. Add `GridPlan::withProblem()` for that. The preview response also carries a `capital` payload of `{quote, minimum, default}` so the page can show the quote, minimum, and default even when the value is valid.

### 4. Precision clamping at the form boundary and after rounding in the plan

`reanchorForSymbol` returns `{ values, problems }` instead of a bare form object:

- Scaled arithmetic spacing, trailing distance, minimum spacing, maximum spacing, and initial spacing pass through `truncateToPrecision` with the market's `price_precision`.
- A positive value that truncates to zero becomes empty and adds a field problem.
- Geometric spacing fractions are not truncated.
- `max_order_quantity` keeps its existing amount-precision truncation and gains the same zero-result problem.
- Quick-preset values are server-derived: `PresetResolver` truncates a positive trailing distance to the resolved price precision, but keeps the original positive threshold when truncation would reach zero. The submitted-distance precision rejection does not apply to quick presets.

`Create.vue` stores `setupProblems`, displays them, and blocks preview/save while any exist. The request layer independently rejects submitted distances with more decimal places than the symbol's price precision, so a direct client cannot bypass the form. It validates only fields used by the selected strategy, skips quick-preset values because they are server-derived, and skips when market data or price precision is unavailable. Source-backed snapshots and edit previews also skip the gate: their distances are read-only or stored, and `UpdateBotRequest` keeps them unchanged, so create preview and create save stay aligned.

In `engine/internal/plan/plan.go`, `applyMarketPrecision` gains a post-round duplicate check. The existing duplicate check in `BuildLevels` runs before rounding; two distinct raw prices can collapse to one venue price. The new check rejects that plan with a `plan.precision` error on `spacing_value`. `openspec/specs/strategy-engine/spec.md` keeps the pre-round runtime rule; the post-round check is deliberately scoped to plan evaluation and is specified in `bot-provisioning`, so no `strategy-engine` delta is needed.

### 5. Exchange changes use the same re-anchor path

The exchange watcher clears the snapshot, resets preview state, marks market anchoring pending, and calls `fetchMarketForSymbol` with `force: true`. `reanchorForSymbol` then scales or clears price-dependent values exactly as it does for a symbol change. Quote-scoped capital is preserved because the symbol's quote asset did not change. If market data is unavailable on the new exchange, the existing clear-and-require-manual-center path applies.

### 6. Labels derive from the symbol

`Create.vue` already computes `quoteAsset(form.symbol)`. Add `baseAsset` and render:

- `Capital allocation (BTC)`, `Center price (BTC)`, `Spacing value (BTC)` for arithmetic, `Trailing distance (BTC)`, `Minimum/Maximum/Initial spacing (BTC)`, `Range low/high (BTC)`.
- `Order quantity (BNB)`, `Max order quantity (BNB)`.
- No suffix for fee rate, percentages, multipliers, counts, or intervals.
- Geometric spacing is labeled as a fraction, not a quote distance.

The shown minimum and derived default use `formatMoney(value, { quote: quoteAsset(form.symbol), precision: market.amount_precision })`, the same rule as the live capital prefill and `openspec/specs/money-formatting/spec.md` § "Amount precision follows the quote asset". When amount precision is unknown, `formatMoney`'s adaptive amount rule applies. They are never formatted with `toFixed()` or bound raw.

The controller passes `setupCapital` config to the page so the browser helper has the same defaults and buffer as the server.

## Risks / Trade-offs

- **A typed amount is cleared on quote change** → Show the new quote and minimum immediately, and keep the amount only when the quote is unchanged. This is deliberate: reinterpreting `1000` from USDT to BTC is worse than asking for a value.
- **Browser and server formulas drift** → Share the same fixture table in `setupCapital.test.js` and `SetupCapitalTest.php`; server validation remains authoritative.
- **Non-stable defaults are small in absolute terms** → The default is a viability floor, not an economic recommendation. The user sees the quote asset and can raise it; the risk limit remains the exposure cap.
- **Manual entry can still be economically inappropriate** → The server enforces a minimum, not a maximum. A user can still enter `1000` BTC by hand. The quote label and minimum make the unit explicit; changing risk limits is a separate decision.
- **Post-round duplicate rejection could invalidate an existing saved configuration on edit** → This change applies the check to preview and create; the edit path uses the same evaluator, so an edit that re-evaluates an existing tiny spacing could now fail. This is correct because the ladder is not executable at venue precision; document the new rejection in `docs/bot-parameters.md` § "Before saving: errors versus advisories" (which `StrategyDocsTest` reads) and verify the wording in that test.
- **Exchange change resets operator-entered geometry** → This matches the existing symbol-change contract and prevents cross-exchange stale values; it is intentionally destructive.

## Migration Plan

No database migration. Deploy the Laravel assets, the frontend build, and the engine image together; the post-round rejection lives in the engine, so a Laravel-only deploy leaves it disabled. The new config defaults are read at runtime. Existing bots and backtests are unchanged. Rollback is a code revert; no stored rows are rewritten. Update `docs/dashboard.md` and `docs/bot-parameters.md` in the same change because documentation phrases are asserted by tests.

## Open Questions

None.
