# Proposal

## Why

The create-bot form has no real market or balance context. A user can choose an untradable symbol, pick a symbol below the exchange minimum, or allocate more quote balance than the account actually holds. CCXT already exposes active markets (`load_markets`) and account balances (`fetch_balance`), but the application exposes only `market(symbol)` and a bot-bound `balances(Bot)` call. The missing piece is a credential-scoped, read-only account snapshot and create-page assistance that uses it.

## What Changes

- Add a credential-scoped, read-only account snapshot of active spot markets and free/used/total balances.
- Include symbol metadata (base/quote, precision, min amount, min notional), credential testnet provenance, capture time, and a truncation flag. Null exchange minimums mean unknown, not zero.
- Cache snapshots briefly with an explicit refresh cooldown, bounded stale fallback, and named rate limiter. Never cache or expose keys, secrets, or unsanitized exchange responses.
- Add explicit read-only snapshot and refresh endpoints. The create page receives only an already-cached snapshot as an optional Inertia prop; a cold cache renders without a private exchange call and the page requests the snapshot asynchronously.
- Use the snapshot to filter selectable symbols and prefill capital **only for live-mode** bots, using the selected symbol's quote balance minus a configured reserve. Paper and backtest-derived bots keep their existing capital behavior.
- Keep manual `BASE/QUOTE` entry and source-run symbols authoritative when the snapshot is unavailable or does not contain the symbol.
- Keep the existing plan evaluator and live-start guard authoritative. Browser-supplied balances are never trusted.
- Document whole-account balance semantics, one-live-bot-per-credential context, read-only versus trade permissions, testnet sandbox funds, cache behavior, and reserve arithmetic.

## Capabilities

### New Capabilities

- `exchange-account-snapshot`: credential-scoped read-only market and balance discovery, cache/failure semantics, create-page assistance, and balance context.

### Modified Capabilities

None. This change adds an optional assistance path and does not alter the existing create, preview, plan-evaluation, or live-start contracts.

## Impact

- Laravel: `ExchangeAccountReader` contract, CCXT implementation, snapshot value objects, cache/service, authorization policy usage, controller/routes, owner credential-list props, and tests.
- Frontend: `Create.vue` symbol selection, live-only capital prefill, stale/unavailable states, money formatting, and JS tests.
- Configuration: `trading.account_snapshot.cache_ttl_seconds` (30), `stale_seconds` (300), `refresh_cooldown_seconds` (10), `max_markets` (300), `capital_reserve_percent` (2), and `capital_reserve_min_quote` (0); corresponding environment variables.
- Documentation: `docs/exchanges.md` and `docs/dashboard.md`, including fixture-asserted keys and feature-test names.
- Database: none. No migration, no schema change, and no live-order-path change.
