# Tasks

## 1. Capital policy

- [x] 1.1 Add `config/bot_setup.php` with `quote_capital_defaults` for USDT, USDC, USD, FDUSD, BUSD, DAI, and TUSD, plus `viability_buffer` => `'1.25'` and `default_utilization` => `'0.8'` as decimal strings, where `default_utilization` is the fallback when a preset omits `utilization`; verify the keys, string types, and defaults in `tests/Unit/SetupCapitalTest.php`, and assert the `quote_capital_defaults` key set equals `config('money.usd_like_quotes')` so a new stablecoin cannot be added to one list only.
- [x] 1.2 Add `SetupCapitalPlan` and `SetupCapital` under `app/Domain/Grid/` with the quick, advanced, stablecoin, buffer, missing-market, zero-minimum, and invalid-symbol branches; verify with `tests/Unit/SetupCapitalTest.php`.
- [x] 1.3 Add `resources/js/Support/setupCapital.js` mirroring the PHP formulas with BigInt arithmetic, and thread the selected preset's `utilization` from `props.presets` into `deriveOrderQuantity` (defaulting to `0.8`); verify with `resources/js/Support/setupCapital.test.js` using the same fixture values as the PHP unit test plus a non-`0.8` utilization fixture.
- [x] 1.4 Document the capital defaults, viability formulas, and buffer in `docs/bot-parameters.md`; verify the documented examples match the unit fixture outputs.

## 2. Server enforcement

- [x] 2.1 Add `GridPlan::withProblem()` and verify it appends an error without changing the existing levels, totals, or other problems in `tests/Unit/EngineGridPlanTest.php`.
- [x] 2.2 Compute the capital plan in `BotController::preview`, append a `plan.minimum_capital` error on field `capital_allocation` when capital is below the floor, and return a `capital` payload of `{quote, minimum, default}`; verify in `tests/Feature/BotPreviewTest.php` with an under-minimum BNB/BTC request.
- [x] 2.3 Resolve the capital plan once in `StoreBotRequest::withValidator`, add a `capital_allocation` error when capital is below the floor, reuse the same plan request for engine evaluation, and skip the policy for source-backed runs; verify with creation tests for reject, accept-at-minimum, and source-backed cases in `tests/Feature/BotCreationTest.php`.
- [x] 2.4 Add `ValidatesMarketPrecision` for the fields actually used by the selected strategy, use it in both create and preview requests, and skip it for quick presets, source-backed snapshots, edit previews, and missing market precision; truncate preset-derived trailing distances to the resolved price precision, clamp venue precision to `Decimal::SCALE`, and keep a positive threshold when truncation would reach zero; verify over-precision create values are rejected and hidden or read-only values are ignored in `tests/Feature/BotCreationTest.php` and `tests/Feature/BotPreviewTest.php`, and cover the preset edge cases in `tests/Unit/BotPresetsTest.php`.
- [x] 2.6 Add preview/save parity coverage for edit requests and the trailing preset at a non-round center in `tests/Feature/BotPreviewTest.php` and `tests/Feature/BotCreationTest.php`.
- [x] 2.5 Pass the `setupCapital` config to the create page and verify the Inertia prop in `tests/Feature/BotCreationTest.php`.

## 3. Frontend capital and labels

- [x] 3.1 Add a quote-aware capital transition helper to `setupCapital.js` covering `auto`, `typed`, `required`, and `source` across same-quote and changed-quote events; verify every transition in `resources/js/Support/setupCapital.test.js`.
- [x] 3.2 Make `restorePaperCapital` require a matching quote and verify the USDT-to-BTC round trip in `resources/js/Support/accountSnapshot.test.js`.
- [x] 3.3 Initialize `capital_allocation` to `''` (no hardcoded `1000`), and replace `capitalTouched` and the bare `paperCapital` string in `Create.vue` with `capitalMode`, `capitalQuote`, `capitalAutoDerived`, and quote-tagged `paperCapital`; apply the policy default after the market response, preserve a policy-derived amount across same-quote symbol/exchange refreshes, re-derive it only when a preset/level/order/center input changes, keep live prefill only for non-typed capital, and keep source capital fixed; when the preview's `capital` payload changes the amount, request a follow-up preview so the displayed plan matches; render the minimum and derived default through `formatMoney` with the quote asset and `market.amount_precision`; verify a `BNB/BTC` minimum of `0.00075` renders as `0.00075` and a USDT-quoted default renders as `1000.00` in `resources/js/Support/money.test.js`, verify with `npm run test:js`, the source assertions in `tests/Feature/BotCreationTest.php`, and a market-unavailable case that asserts `capital_allocation` is empty.
- [x] 3.4 Label capital, center price, arithmetic spacing, trailing distance, dynamic spacing, and range fields with the quote asset, and order quantity fields with the base asset, leaving rates and percentages unitless; verify with `npm run build` and a `Create.vue` source assertion in `tests/Feature/BotCreationTest.php`.
- [x] 3.5 Update the create-bot section of `docs/dashboard.md` for quote-scoped capital, stablecoin defaults, the viability floor, and asset labels, replacing the stale "at a 1000 capital allocation" sentence with "at the default capital for a stablecoin quote (1000 quote units, raised to the symbol's viability floor when higher)"; verify `tests/Unit/DashboardDocsTest.php` still passes and the documented route names are unchanged.

## 4. Re-anchoring, precision, and exchange changes

- [x] 4.1 Change `reanchorForSymbol` to return `{ values, problems }`, truncate arithmetic spacing and absolute distances to `market.price_precision`, and report positive values that truncate to zero; verify with `resources/js/Support/botSetup.test.js`.
- [x] 4.2 Display re-anchor problems in `Create.vue`, block preview and save while any exist, and verify the source assertions in `tests/Feature/BotCreationTest.php`.
- [x] 4.3 Re-fetch market data and re-anchor on exchange change using the same path as symbol change, while preserving same-quote capital; verify with `npm run test:js`, `npm run build`, and a `Create.vue` source assertion for the exchange watcher.
- [x] 4.4 Update the create-bot section of `docs/dashboard.md` for exchange re-anchoring and precision clamping; verify `tests/Unit/DashboardDocsTest.php` passes.

## 5. Engine post-round validation

- [x] 5.1 Add a post-round duplicate-price check to `applyMarketPrecision` in `engine/internal/plan/plan.go` and return one `plan.precision` error on `spacing_value`; verify with a Go plan test where two raw prices collapse to one venue price.
- [x] 5.2 Verify the Laravel mapping of the new engine error through `tests/Unit/EngineGridPlanTest.php` with a market precision that collapses `BNB/BTC` levels.
- [x] 5.3 Document the post-round duplicate rejection in `docs/bot-parameters.md` § "Before saving: errors versus advisories" and assert the `plan.precision` duplicate wording in `tests/Unit/StrategyDocsTest.php`.

## 6. Integration verification

- [x] 6.1 Run `openspec validate symbol-aware-bot-creation --strict` and confirm the change is valid.
- [x] 6.2 Run the full PHP suite with the test environment overrides and confirm it passes.
- [x] 6.3 Run `npm run test:js` and `npm run build` and confirm both pass.
- [x] 6.4 Run PHPStan and Pint and confirm no new findings.
- [x] 6.5 Run `go test ./...` in `engine/` and confirm the plan test passes.

## Workflow follow-up

- Archive the change after review and verification, then confirm the archived `bot-provisioning` spec contains the new requirements.
