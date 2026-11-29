# Design

## Context

See `proposal.md` for motivation. The current `Bots/Show.vue` stacks four stat cards, controls, protective exits, a two-thirds-width ladder, inventory, then the open-orders and fills tables. Quantities are rendered directly from 16-decimal Eloquent strings in inventory, open orders, and fills. `money-formatting` already requires quantities to preserve meaningful precision, and `BotDetailTest` pins several source strings and payload values.

## Goals / Non-Goals

**Goals:**
- Make open orders the dominant monitoring surface and the ladder a bounded secondary panel.
- Reuse the dashboard's compact density system so the two pages feel related.
- Remove insignificant trailing zeroes from displayed quantities without rounding.
- Preserve polling, controls, exits, comparison, cancel, archive, empty states, and all existing test contracts.

**Non-Goals:**
- No backend payload, route, migration, configuration, or dependency changes.
- No change to the grid-activity page, plan preview, or backtest pages. Their quantity surfaces stay as-is and are explicit follow-ups.
- No new table columns, order filtering, or pagination.
- No replacement of the existing start/pause/stop/archive or live-confirmation flows.
- No product behavior outside bot detail. CI gains the existing JavaScript test command only.

## Decisions

### 1. In-content header and dashboard density

Drop the layout `#header` band for this page and use the dashboard wrapper: `mx-auto max-w-7xl px-4 pb-10 pt-5 sm:px-6 sm:pt-6 lg:px-8`, with 16px mobile / 20px desktop band gaps. Cards use `rounded-lg border border-slate-700 bg-slate-800`, padding `p-4 sm:p-5`, and hairline dividers. Type floors: 12px meta, 14px body, 18px KPI values, 20px page title, `tabular-nums` for numbers.

The header has two rows: identity, mode/status/desired-status chips, and primary actions; then the symbol/strategy/exchange meta, a Back to bots link, and secondary links. The page title is the in-content `<h1 class="text-xl ...">`; card headings are `<h2>`. Keep `<Head :title="`Bot ${bot.name}`" />`. Primary actions remain Start, Pause, Stop, and Archive. Edit, Grid activity, and Activity log are secondary links. The live-confirmation field and all three error channels (`confirmation`, `action`, `engine`) stay directly below the header when required.

### 2. One flat summary strip

Replace the four equal stat cards with a four-item strip: realized P&L, unrealized P&L, fees paid, and base inventory. Use `grid grid-cols-2 gap-4 sm:grid-cols-4`, so narrow screens wrap into two rows without horizontal scrolling. Money uses `formatMoney`/`formatSignedMoney`; base inventory uses the new `formatQuantity`. Mode, status, and desired status move into header chips, so they no longer consume KPI space.

The inventory rail keeps quote, average entry, and reference price only. Base inventory and fees move to the summary strip so they are not shown twice. The open-orders card header shows `openOrders.length`; `bot.open_orders_count` is not loaded on this page and would always be zero.

### 3. Open orders first, ladder bounded, settings before comparison

Desktop uses a 12-column grid:

- Open orders `lg:col-span-8`, inventory `lg:col-span-4`.
- Recent fills `lg:col-span-8`, grid ladder `lg:col-span-4`.
- Protective exits `lg:col-span-6`, risk limits `lg:col-span-6`.
- Backtest comparison full width last.

Narrow screens stack in reading order: header, summary strip, open orders, inventory, fills, ladder, settings, comparison.

The ladder keeps its header summary (center, spacing, level count) and a `max-h-64 overflow-y-auto` list with `tabindex="0"`, an aria-label, and a focus-visible ring. Rows keep price, plan side, state, and the actual order side when it differs, using the existing `orderForLevel(level)` expression unchanged. Drop the fixed `w-16`/`w-24` widths: price is right-aligned and tabular, side/state sit on one line, and the level label sits under the price. Never render `grid.spacing_value` raw. Format spacing like the grid-activity summary: geometric as `(Number(spacing) * 100).toFixed(2)` with `%`; arithmetic with `formatPrice(spacing)` imported from `@/Support/gridActivity.js`. This keeps small arithmetic spacing visible instead of rounding it to `0.00`.

Empty states stay explicit and compact: `No open orders.`, `No fills yet.`, and `No active grid yet.` The open-orders card must not reserve fixed height when empty.

Alternatives rejected: a collapsed ladder (the user asked for compact, not hidden), a full-width ladder below orders (too tall), and tabs (hides context).

### 4. Collapse only the backtest comparison

The comparison becomes a native `<details>` element, closed by default, as the final band, with a `<summary>` carrying the title and modified-since-creation badge. Existing metrics, source link, capital values, and caveat move inside. The native disclosure preserves keyboard behavior and lets the page stay short when the comparison is not in use. The comparison still does not render when the source is absent. Because the page uses `preserveState` polling, an expanded disclosure stays expanded while its values refresh.

### 5. Shared `formatQuantity`

Add `formatQuantity` to `resources/js/Support/money.js`, reusing the existing decimal normalization and trimming only trailing zeroes in the fraction:

- `0.010000000000000000` -> `0.01`
- `1.0000000000000000` -> `1`
- `0.00000001` -> unchanged
- `0.0026666666666667` -> unchanged
- `0.0000000000000000` -> `0`
- `-0.0000000000000000` -> `0` (never `-0`)
- `null`/empty -> `0`

It never rounds and never converts the decimal string to a binary float for trimming; it reuses the existing normalization. Apply it only to `inventory.base`, `order.quantity`, and `fill.quantity`. Prices continue to use `formatMoney`. The grid-activity table and `PlanPreview.vue` are out of scope; the shared helper makes those follow-ups trivial.

Alternatives rejected: trimming in the backend (the payload is a decimal contract and tests assert exact strings), and `toFixed`/binary-float conversion for trimming (loses significant precision).

### 6. Tables, empty states, and accessibility

Keep `overflow-x-auto` wrappers on the open-orders and fills tables, `scope="col"` on headers, and the count badge outside the table markup. Keep 12px uppercase table headers and 8-10px vertical row padding. Status never relies on color alone: text labels and signs carry the meaning. Preserve focus-visible rings on links, buttons, and the keyboard-scrollable ladder. The exits form becomes a 2-column layout inside its 6/12 card rather than the current 4-column grid.

### 7. Preserve existing behavior and test literals

Keep the 5-second partial reload, resume/cancel/archive calls, exit form fields and `submittedMoney` behavior, live confirmation, comparison metrics and caveat, and the exact source expressions required by `BotDetailTest` and related UI tests. Update `docs/dashboard.md` for the new hierarchy, empty states, disclosure, and quantity presentation.

## Risks / Trade-offs

- **A 4/12 ladder can feel cramped for long prices.** Drop fixed widths, use compact rows and tabular numbers, and verify at `lg` and 375px.
- **Collapsing the comparison hides secondary detail.** The summary keeps the title and modified badge visible; content is one native click away and stays open across polls.
- **Trimming could hide a meaningful zero.** The helper removes only trailing zeroes and never rounds; tests cover small, repeating, zero, and negative-zero values.
- **Header actions may crowd mobile.** Primary actions stay on the first row and secondary links wrap; verify at 375px.
- **Test drift.** Preserve the existing literals and add assertions for ordering, empty states, formatter bindings, and the disclosure before changing the template.

## Migration Plan

Frontend-only product change plus the CI test command. Deploy the helper and template together; rollback is a revert. Verify `npm run test:js`, `npm run build`, the focused bot-detail suites, the full PHP suite, and `openspec validate --strict`.

## Open Questions

None.
