# Tasks

## 1. Quantity formatter

- [x] 1.1 Add failing unit tests to `resources/js/Support/money.test.js` for padded (`0.010000000000000000`), whole (`1.0000000000000000`), small (`0.00000001`), repeating (`0.0026666666666667`), zero, negative-zero (`-0.0000000000000000`), negative (`-0.01`), and empty/null quantities; confirm the new tests fail against the current exports.
- [x] 1.2 Implement `formatQuantity` in `resources/js/Support/money.js` by reusing the existing decimal normalization and trimming only insignificant trailing zeroes without rounding; normalize signed zero to `0`; verify the focused money tests pass.
- [x] 1.3 Apply `formatQuantity` to `inventory.base`, `order.quantity`, and `fill.quantity` in `Bots/Show.vue`; add source assertions in `BotDetailTest` for those bindings and assert the templates no longer contain raw `inventory.base`, `order.quantity`, or `fill.quantity`; verify the focused PHP test passes.

## 2. Header, summary, and monitoring bands

- [x] 2.1 Add failing source assertions in `BotDetailTest` for: no `<template #header>`; `<h1` page title; `route('bots.index')`; `desired_status`; all three error channels (`errors?.confirmation`, `errors?.action`, `errors?.engine`); the realized/unrealized/fees/base-inventory summary; `grid-cols-2` and `sm:grid-cols-4`; `lg:col-span-8` / `lg:col-span-4`; `max-h-64`; `tabindex="0"`; `<details`; `openOrders.length`; the three empty-state strings; and `strpos` ordering that puts `Open orders` and `Recent fills` before `Grid ladder`, and `Protective exits` before `Backtest comparison`. Confirm they fail before the template rewrite.
- [x] 2.2 Replace the layout header band with the two-row identity/status/action header. Keep the `Head` title, Back to bots link, mode/status/desired-status chips, primary Start/Pause/Stop/Archive actions, secondary Edit/Grid activity/Activity log links, live-confirmation field, and all three error channels. Verify the focused PHP tests cover the existing `bot.name`, `bot.exchange`, confirmation, and error literals.
- [x] 2.3 Replace the four stat cards with the flat summary strip (2x2 below `sm`, 4 across at `sm`+) and move open orders ahead of the ladder in the 8/12 and 4/12 monitoring bands. Use `openOrders.length` for the card count. Preserve `orderForLevel(level)` and the plan-side/order-side mismatch display. Verify with `BotDetailTest`.
- [x] 2.4 Implement the inventory rail (quote, average entry, reference price only), compact fills table, and bounded keyboard-scrollable ladder card. The ladder header shows center, level count, and formatted spacing: geometric as a percentage, arithmetic via `formatPrice` from `@/Support/gridActivity.js`; never render raw spacing. Drop fixed ladder row widths, keep price tabular/right-aligned, and preserve `No open orders.`, `No fills yet.`, and `No active grid yet.` Verify `npm run build` and the focused PHP test.
- [x] 2.5 Run a density and accessibility pass: 12px meta floor, 14px body, `tabular-nums`, `overflow-x-auto` table wrappers, `scope="col"`, focus-visible rings, count badges outside tables, and no color-only status. Verify at 1024px and 375px, then run `npm run build`.

## 3. Settings, comparison, and docs

- [x] 3.1 Place protective exits and risk limits in a settings band after the monitoring bands and before the comparison. Keep fields, labels, payloads, `submittedMoney`, and the `does not sell inventory` text; change the exits form to two columns inside its 6/12 card. Verify `BotDetailTest` and `BotControlFeedbackTest`.
- [x] 3.2 Convert the backtest comparison to a closed native `<details>` disclosure as the final band, preserving every metric, source link, caveat, and the modified-since-creation indicator. Confirm polling does not collapse an expanded disclosure. Verify `BotDetailTest` and `npm run build`.
- [x] 3.3 Update `docs/dashboard.md` to describe the new hierarchy, empty states, bounded ladder, collapsed comparison, and quantity presentation. Verify `DashboardDocsTest`.
- [x] 3.4 Run the focused `BotDetailTest`, `BotControlFeedbackTest`, `BotListViewTest`, `BotEditPageTest`, `BotEditUiTest`, and `tests/Unit/DashboardDocsTest.php` suites.

## 4. Integration

- [x] 4.1 Run `npm run test:js` and `npm run build`; confirm both pass.
- [x] 4.2 Run the full PHP suite with the documented test environment overrides; confirm no regressions.
- [x] 4.3 Run `openspec validate redesign-bot-detail-layout --strict` and confirm the change is valid.
- [x] 4.4 Add `npm run test:js` to the frontend step in `.github/workflows/ci.yml` so the quantity precision tests gate pull requests; verify the workflow YAML remains valid.

## Workflow follow-up

- Archive the change after review and verification.
- Confirm the archived main specs contain the bot-detail composition and quantity requirements.
- Widen the `money-formatting` Purpose when syncing so it covers base-asset quantity precision, not only monetary amounts.
