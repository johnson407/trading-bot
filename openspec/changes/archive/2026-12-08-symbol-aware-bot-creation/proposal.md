# Proposal

## Why

The create-bot form treats every setup value as if the pair were quoted in a stablecoin. `capital_allocation` defaults to `1000` and is carried unchanged when the quote asset changes. On `BNB/BTC`, that number becomes 1000 BTC, the quick preset derives roughly 16,666 BNB per level, and the default `1000` quote risk cap is also interpreted as 1000 BTC, so the preview does not warn. The center price is symbol-aware and guarded, but capital, arithmetic spacing, distances, and order sizing are not consistently re-anchored.

## What Changes

- Make `capital_allocation` explicitly quote-denominated and never carry its number across a quote-asset change.
- When capital is untouched and the new quote is a known stablecoin, default it to the configured stablecoin amount raised to the viability floor when that is higher; otherwise derive a market-viability floor from the selected symbol's minimum amount, minimum notional, center price, level count, and preset utilization, plus a configured buffer.
- When the user has typed capital and the quote asset changes, clear it rather than silently reinterpreting the old number, and show the required minimum so the user can re-enter it.
- Compute and expose a minimum viable capital for the selected symbol and strategy, and reject a submitted capital below it before engine evaluation.
- Label every quote-denominated setup field with the actual quote asset, for example `Capital allocation (BTC)` and `Arithmetic spacing (BTC)`.
- Re-anchor price-dependent setup state on exchange change as well as symbol change, because market rules are exchange-specific.
- Round re-anchored arithmetic spacing, trailing distance, and dynamic spacing boundaries to the symbol's price precision, and reject values that round to zero or below the venue minimum.
- Keep geometric spacing as a fraction and keep presets symbol-agnostic.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `bot-provisioning`: The setup flow's capital default, quote-unit labeling, symbol and exchange re-anchoring, and price-precision handling become symbol-aware. Eight new requirements are added alongside the existing "Symbol change invalidates price-dependent setup values" requirement, covering capital scoping and viability, quote/base labels, exchange re-anchoring, and distance precision.

## Impact

- Frontend: `resources/js/Pages/Bots/Create.vue`, `resources/js/Support/setupCapital.js`, `resources/js/Support/botSetup.js`, `resources/js/Support/accountSnapshot.js`, and `resources/js/Support/money.js` usage.
- Backend: `app/Http/Controllers/BotController.php` (create-page prop and preview), `app/Http/Requests/StoreBotRequest.php`, `app/Http/Requests/PreviewBotRequest.php`, `app/Domain/Grid/SetupCapital.php`, `app/Domain/Grid/PresetResolver.php`, `app/Domain/Grid/ValueObjects/GridPlan.php`, and `config/bot_setup.php`. `SetupCapital` reuses `GridDerivation::orderQuantity` and `Symbol::quote`, which are unchanged.
- Engine: `engine/internal/plan/plan.go` (post-round duplicate-level check) and its Go plan test.
- Docs: `docs/dashboard.md` and `docs/bot-parameters.md` are executable doc fixtures and must describe the new defaults, labels, minimum-capital behavior, and the post-round rejection.
- Tests: bot creation and preview feature tests, Go plan tests, quote-aware setup-capital, `botSetup`, and account-snapshot JS unit tests, and documentation fixtures.
- No database migration is required. The engine plan evaluator already checks pre-round precision and minimums; this change adds a post-round duplicate check and prevents the form from submitting values that are guaranteed to fail.
- Out of scope: changing the quote-denominated risk-limit defaults. The create flow will no longer supply a cross-quote capital value, so the immediate `BNB/BTC` failure is removed without redefining account risk limits.
