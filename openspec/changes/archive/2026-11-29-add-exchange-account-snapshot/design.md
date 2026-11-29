# Design

## Context

See `proposal.md` - Why. CCXT already loads markets and fetches balances, but the current exchange contract exposes one symbol at a time and balance lookup requires a `Bot`. The create page therefore has no symbol metadata or balance context. This change adds a read-only, credential-scoped snapshot and uses it only as assistance; the existing plan evaluator and live-start guard remain authoritative.

## Goals / Non-Goals

**Goals:**

- Give the create page active spot symbols, exchange minimums/precision, and account balances.
- Keep the snapshot read-only, owner-scoped, sanitized, and short-lived.
- Prefill capital only for live bots, using the selected quote asset and a configured reserve.
- Preserve manual symbol entry, source-run symbols, and existing paper/backtest behavior.

**Non-Goals:**

- Changing order placement, plan evaluation, live-gate, credential, or balance checks.
- Trusting browser-supplied balances or bypassing live-start validation.
- Supporting margin, futures, or non-spot balances.
- Aggregate exposure or multi-credential portfolio allocation.

## Decisions

### Separate credential-scoped reader

Add an `ExchangeAccountReader` contract that accepts an `ExchangeCredential` and returns an `AccountSnapshot`. Do not widen `ExchangeClient` or create a temporary bot. Extract the existing credential option construction and `precisionToDecimals()` logic into shared helpers so the reader does not duplicate decryption, testnet, or precision logic.

The reader is constructed per request, never as a container singleton. `CcxtExchangeClient` caches its private client on the instance, so a shared reader could retain stale credentials.

### Snapshot shape

Value objects use bcmath decimal strings, not floats. CCXT numeric values pass through `Number::decimalString()` before `Decimal::of()`.

- `AccountSnapshot`: credential id, exchange, testnet (from `ExchangeCredential::testnet`), captured-at UTC, markets, balances, truncated flag.
- `AccountMarket`: symbol, base, quote, active, price precision, amount precision, nullable min amount, nullable min notional. Null minimums mean unknown, not zero.
- `AccountBalance`: asset, free, used, total.

The response never contains API keys, secrets, passphrases, raw CCXT payloads, or unsanitized error bodies.

### Cache, freshness, and limits

Config keys under `trading.account_snapshot`:

| Key | Default | Env |
|---|---|---|
| `cache_ttl_seconds` | 30 | `TRADING_ACCOUNT_CACHE_TTL` |
| `stale_seconds` | 300 | `TRADING_ACCOUNT_STALE_SECONDS` |
| `refresh_cooldown_seconds` | 10 | `TRADING_ACCOUNT_REFRESH_COOLDOWN` |
| `max_markets` | 300 | `TRADING_ACCOUNT_MAX_MARKETS` |
| `capital_reserve_percent` | 2 | `TRADING_ACCOUNT_RESERVE_PERCENT` |
| `capital_reserve_min_quote` | 0 | `TRADING_ACCOUNT_RESERVE_MIN_QUOTE` |

The cache key is `exchange-account:{credentialId}:{credential.updated_at.timestamp}`. Entries are stored for `stale_seconds` (300) so the stale window is reachable; freshness is derived from `captured_at + cache_ttl_seconds` (30), not from the cache TTL. A fresh read makes no exchange call. A read older than the fresh window but younger than the stale cap attempts one refresh, subject to the 10-second cooldown; if that refresh fails, the stale snapshot is returned. Beyond the stale cap the response is explicitly unavailable. A cold cache with an active cooldown returns unavailable with `retry_after_seconds` and makes no exchange call. Failure never becomes a zero balance. Deleting a credential purges its snapshot keys; saving a credential naturally invalidates via the `updated_at` key. If markets succeed but the balance read fails, return the markets with balances explicitly unavailable rather than zero.

Markets are filtered to active spot symbols, ordered deterministically by symbol, and capped at `max_markets` with `truncated: true` when more exist. Requests use a named `account-snapshot` rate limiter.

### Delivery and authorization

`BotController::create` may attach only an already-cached snapshot as an optional Inertia prop. It must not call `load_markets` or `fetch_balance`; a cold cache renders `snapshot: null` and the page requests it asynchronously. The page also receives the owner's credentials as `[{id, exchange, testnet}]` so it can resolve the credential for the selected exchange without exposing masked keys or secrets. A missing credential for the selected exchange renders no snapshot.

Routes:

- `GET /exchange-credentials/{credential}/account-snapshot`
- `POST /exchange-credentials/{credential}/account-snapshot/refresh`

Both use auth, verified email, the named throttle, and `$this->authorize('view', $credential)` in the controller. The service itself does not perform authorization. Refresh returns a snapshot or a structured unavailable response, not an exception page.

### Live-only create-page assistance

The create page defaults to paper mode. Capital prefill applies only when the user selects live mode:

`capital = max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote)`

The quote asset comes from the selected symbol (`ETH/BTC` uses BTC). If the snapshot lacks that asset, the free amount is missing or non-positive, or the reserve consumes the balance, keep the current capital value and show that no usable free quote balance is available. Never overwrite a user-edited value or a backtest-derived value.

Display balances with `formatMoney()` and prefill to two decimals. Submit the exact raw amount through `submittedMoney()` so an untouched prefill is not rounded. The page tracks whether capital still holds its own prefill; switching from live back to paper restores the previous paper/default or source-derived value only while it is untouched. A typed value is never reverted. Paper mode may show balances as reference only and never seeds capital or P&L from them.

### Symbols, source runs, and fallbacks

Offer snapshot symbols only when the snapshot is usable and a source run does not lock the symbol. Manual `BASE/QUOTE` entry remains available. A cold cache, unavailable snapshot, or symbol missing from the snapshot falls back to manual entry and must not block paper creation. The plan evaluator remains the authority for grid validity, and live start still uses `LiveModeGuard`.

### Balance context and permissions

Balances are labelled whole-account, not per-bot. Testnet provenance comes from the credential and testnet balances are labelled sandbox funds. Read-only keys may power discovery; live trading still requires trade permission with withdrawals disabled. Permission failures are sanitized. The create page shows the one-live-bot-per-credential and shared-wallet context.

## Risks / Trade-offs

- [Stale snapshot suggests an outdated balance] -> Capture time, cooldown, bounded stale fallback, and explicit unavailable state.
- [Credential rotation serves old data] -> Cache key includes `updated_at`; save/delete purge.
- [Create page blocks on exchange calls] -> Initial render uses cache only; refresh is asynchronous and rate-limited.
- [Paper bot appears to have real funds] -> Prefill is live-only; paper shows reference-only balances and no real balance.
- [Snapshot symbol filter breaks source-run or manual entry] -> Manual fallback and source-locked symbols take precedence.
- [Exchange returns floats or unknown minimums] -> `Number::decimalString()`, `Decimal`, and nullable minimums.

## Migration Plan

No database migration. Add config keys, cache service, endpoints, page wiring, and docs. Purging happens in the existing credential save/delete paths. Rollback: disable snapshot loading and remove the page assistance; no stored data or order state is affected.

## Open Questions

None.
