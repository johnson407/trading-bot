# Exchange Connectivity

## Supported exchanges

Binance is the default exchange. CCXT is the only exchange integration; the
application does not implement custom exchange adapters for the MVP. A bot may
select any exchange listed in `trading.exchanges`; the list defaults to
`binance` and is configured with the comma-separated `TRADING_EXCHANGES`
environment variable.

Configuration keys:

| Key | Environment variable | Default |
| --- | --- | --- |
| `trading.exchanges` | `TRADING_EXCHANGES` | `binance` |
| `trading.default_exchange` | `TRADING_DEFAULT_EXCHANGE` | `binance` |
| `trading.live_enabled` | `TRADING_LIVE_ENABLED` | `false` |
| `trading.paper.fee_rate` | `TRADING_PAPER_FEE_RATE` | `0` |
| `trading.exchange.timeout_ms` | `TRADING_EXCHANGE_TIMEOUT_MS` | `15000` |
| `trading.exchange.rate_limit_ms` | `TRADING_EXCHANGE_RATE_LIMIT_MS` | `1000` |
| `trading.exchange.max_retries` | `TRADING_EXCHANGE_MAX_RETRIES` | `3` |
| `trading.exchange.retry_delay_ms` | `TRADING_EXCHANGE_RETRY_DELAY_MS` | `250` |
| `trading.exchange.sandbox` | `TRADING_EXCHANGE_SANDBOX` | `false` |
| `trading.failure.max_consecutive` | `TRADING_MAX_CONSECUTIVE_FAILURES` | `3` |
| `trading.reconciliation.tolerance` | `TRADING_RECONCILIATION_TOLERANCE` | `0.0001` |
| `trading.orders.sync_interval_seconds` | `TRADING_ORDER_SYNC_SECONDS` | `5` |
| `trading.tick.interval_seconds` | `TRADING_TICK_INTERVAL` | `10` |
| `trading.tick.stale_after_seconds` | `TRADING_STALE_TICK_SECONDS` | `180` |
| `trading.account_snapshot.cache_ttl_seconds` | `TRADING_ACCOUNT_CACHE_TTL` | `30` |
| `trading.account_snapshot.stale_seconds` | `TRADING_ACCOUNT_STALE_SECONDS` | `300` |
| `trading.account_snapshot.refresh_cooldown_seconds` | `TRADING_ACCOUNT_REFRESH_COOLDOWN` | `10` |
| `trading.account_snapshot.max_markets` | `TRADING_ACCOUNT_MAX_MARKETS` | `300` |
| `trading.account_snapshot.capital_reserve_percent` | `TRADING_ACCOUNT_RESERVE_PERCENT` | `2` |
| `trading.account_snapshot.capital_reserve_min_quote` | `TRADING_ACCOUNT_RESERVE_MIN_QUOTE` | `0` |

Check the effective values with:

```bash
php artisan config:show trading
```

## Binance API keys

1. Sign in to Binance and open **API Management**.
2. Create an API key labelled for this bot.
3. Enable **Enable Reading** and **Enable Spot & Margin Trading**.
4. Do **not** enable withdrawals. The application never needs withdrawal
   permission.
5. Restrict the key to the server's egress IP address where possible.
6. Store the key and secret through the dashboard or
   `App\Actions\SaveExchangeCredential`; they are encrypted with the
   application `APP_KEY`.

Credentials are encrypted at rest, hidden from JSON serialization, and masked
as `abcd****5678`. A user may keep multiple labeled credentials per exchange
(for example real and testnet). Saving new secrets rotates the selected
credential in place; creating a credential adds a new labeled row. A credential
used by an active live bot cannot have its keys, testnet flag, or revocation
changed until that bot is stopped. The same mutations stay blocked while a
stopped live bot still has pending, open, or partially filled orders, because
the engine may still need the credential to cancel them. Revocation clears the
stored keys and keeps the label for bot history. A revoked credential is
read-only; save a new credential instead of restoring secrets to it.

## Read-only account snapshot

The create-bot form can request a credential-scoped, read-only account snapshot
with active spot markets and free/used/total balances. It never places an order
or requires a bot. Routes are
`GET /exchange-credentials/{credential}/account-snapshot`
(`exchange-credentials.account-snapshot`) and
`POST /exchange-credentials/{credential}/account-snapshot/refresh`
(`exchange-credentials.account-snapshot.refresh`). Both require a signed-in,
verified owner and use the named `account-snapshot` throttle.

The payload contains symbol base/quote, price and amount precision, and nullable
minimum amount/notional. A `null` minimum means the exchange did not report one;
it is not zero. Markets are limited to active spot symbols, sorted by symbol,
and capped at `trading.account_snapshot.max_markets` with `truncated: true`.
CCXT values pass through `Number::decimalString()` before `Decimal`, so tiny
floats never reach the domain. Responses never include API keys, secrets,
passphrases, raw CCXT payloads, or unsanitized exchange error bodies.

Snapshots are cached under `exchange-account:{credentialId}:{updatedAt}` for the
300-second stale window. They are fresh for 30 seconds from `captured_at`; a
fresh read makes no exchange call. A stale read attempts at most one refresh per
10-second cooldown and falls back to the cached snapshot while it is younger
than 300 seconds. Beyond that window, or in a cold cache with an active
cooldown, the response is explicitly unavailable with `retry_after_seconds`.
Failures never become a zero balance. If markets load but the balance read
fails, the markets are returned with `balances_available: false`. Rotating a
credential changes `updated_at` and selects a new cache key; deleting it purges
the snapshot and cooldown keys. The create page's initial Inertia prop contains
only an already-cached snapshot; a cold cache never performs a private exchange
call during page render.

Whole-account balances are read only for an active credential. A revoked
credential is not offered in selectors and its snapshot endpoints return 404.

Balances are whole-account, not reserved for one bot, and every bot on a
credential shares the same wallet. A user may run at most one active live bot
per exchange and effective testnet mode: the selected credential's `testnet`
flag OR `trading.exchange.sandbox`. A real-flagged bot and a testnet-flagged bot
can therefore run together, while two real bots on one exchange cannot. Changing
a live bot's bound credential requires the bot to be stopped with no pending,
open, or partially filled orders and no fills; once a bot has traded, create a
new bot for the replacement credential rather than carrying its inventory into
another account. Testnet balances are labelled sandbox funds. API keys with
read-only permission can power market and balance discovery. Live trading still requires spot-trade
permission with withdrawals disabled, and discovery permission never satisfies
the live gate.

Live-only capital prefill uses the selected symbol's quote asset and computes
`max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote)`. For
example, 1000 free `USDT` with a 2 percent reserve and a zero floor displays
`980.00`, while 0.05 free `BTC` for `BNB/BTC` displays `0.049` at BTC amount
precision (and an exact computed `0.004923` shows as `0.004923`, not `0.00`).
The untouched raw amount is submitted, not the rounded display. A missing or
non-positive quote balance leaves the current value unchanged. Paper
and backtest-derived capital never use exchange balances. A missing or
non-positive quote balance leaves the current value unchanged. The Go plan
evaluator and `LiveModeGuard` remain authoritative.

Feature tests: `tests/Feature/ExchangeAccountSnapshotEndpointTest.php`,
`tests/Feature/ExchangeAccountSnapshotServiceTest.php`, and
`tests/Feature/ExchangeAccountReaderTest.php`; JS helper coverage lives in
`resources/js/Support/accountSnapshot.test.js`.

## Fill fee currency

Every fill records a fee currency derived from the traded pair. Paper fills use
the bot's quote asset, so a `BNB/BTC` paper fill records its fee in `BTC`. Live
fills retrieve venue trade records for each filled order (for example Binance
`myTrades`) and preserve the reported commission asset, including a base asset
or a third asset such as `BNB`. A fee amount reported without an asset is
recorded with an empty fee currency and does not change inventory, realized P&L,
or fees paid; failed trade retrieval fabricates no fee or currency. When the
venue reports no fee, the configured fee-rate fallback uses the bot's quote
asset. When neither a reported fee asset nor a canonical bot symbol is available,
mapping fails closed instead of assuming `USDT`. The MAX adapter returns an
explicit unsupported trade-lookup error because MAX live remains blocked.

A quote-asset fee reduces quote inventory; a base-asset fee reduces base
inventory; both affect realized P&L and fees paid as documented in
[risk.md](risk.md). Third-asset fees are recorded only without changing
inventory, realized P&L, or fees paid.

## Testnet

Set `TRADING_EXCHANGE_SANDBOX=true` and use testnet API keys. When a credential
has `testnet = true`, the CCXT client calls `set_sandbox_mode(true)` and passes
the `sandbox` option, so orders go to the exchange testnet rather than the live
market. Testnet keys are separate from production keys.

## Paper versus live

Paper is the default mode for every bot.

- Paper mode reads public market data only. Private calls and order placement
  through `PaperExchangeClient` throw a normalized `unsupported` error.
- Paper orders are simulated by the engine: a buy fills when the market price is
  at or below its limit, a sell fills when the market price is at or above its
  limit. A fill uses the better of the limit and the observed market price and
  fills the order's full remaining quantity; fees use `trading.paper.fee_rate`.
  Fills are evaluated at engine tick time, so a price that crosses and recrosses
  a limit between ticks is not guaranteed to fill.
- Live mode uses the bot's encrypted credential and places real limit orders
  from the Go engine. `TRADING_LIVE_ENABLED` defaults to `false`; a closed gate
  pauses the live bot and records a risk event. See [runtime.md](runtime.md).
- The first rollout target is Binance testnet with `TRADING_EXCHANGE_SANDBOX=true`
  or a credential marked `testnet`. Testnet requests must use
  `https://testnet.binance.vision`; a custom relay or production host is refused.
- Live execution also requires per-bot confirmation with a passing free-quote
  balance check. There is no automatic fallback from live to paper.
- Production real-money live trading requires Johnson's explicit yes for that
  exact action. The code path exists, but do not enable it locally or in CI.
- MAX has the same adapter interface but is proven against fakes only in this
  change. Adding `max` to `TRADING_EXCHANGES` registers the adapter for form
  selection; its live client stays blocked until a separate MAX proof. There is
  no MAX live or testnet approval and no MAX soak in this change.

Laravel publishes the control command; the engine owns live order placement,
idempotent client order IDs, reconciliation, partial fills, and failure
handling. If the engine is unreachable during stop or kill-switch, Laravel
cancels open live orders locally through `CancelBotOrders` as an emergency
measure. The engine still consumes in-band `order.cancel` and `kill_switch`
commands when healthy.

## Public price history for grid activity

The grid activity page fetches public OHLCV candles for the bot's exchange and
symbol; it does not use API keys or private endpoints. Each range maps to one
timeframe and a bounded candle count: 1 hour to 1-minute (60), 6 hours to
5-minute (72), 24 hours to 5-minute (288, the default), and 7 days to 1-hour
(168). Successful results are cached for 60 seconds and failures for 30 seconds,
with a short single-flight lock so concurrent page loads do not stampede the
exchange. The fetch uses one attempt with a 5-second timeout, so a dead exchange
degrades the page instead of retrying for the normal three-attempt path.

| Config key | Default | Purpose |
| --- | --- | --- |
| `trading.grid_activity.default_range` | `24h` | Range used when `?range=` is absent or unknown |
| `trading.grid_activity.cache_seconds` | `60` | Successful candle cache lifetime |
| `trading.grid_activity.failure_cache_seconds` | `30` | Failed candle cache lifetime |
| `trading.grid_activity.request_timeout_ms` | `5000` | Public market-load and candle timeout |
| `trading.grid_activity.max_attempts` | `1` | Attempts for the public candle path |
| `trading.grid_activity.max_markers` | `2000` | Fills and cancels returned per page |
| `trading.grid_activity.max_grids` | `200` | Ladders returned per page |

## Rate limiting and retries

CCXT's built-in rate limiter is enabled. The wrapper retries only transient
`connection` and `rate_limit` errors using exponential backoff
(`retry_delay_ms * 2^(attempt-1)`). Rejected orders, authentication failures,
insufficient balance, and not-found errors are not retried.

The Go engine has its own private-call path. It honors a venue's `Retry-After`
per bot and blocks both placement and reconciliation until that instant. A
rate-limited reconcile is therefore not retried on the next scheduler pass.

## Failure handling

Each failed exchange operation increments the bot's consecutive failure count.
A successful operation resets it. The Go runtime currently uses a fixed
threshold of three failed ticks: it pauses the bot, cancels open orders, and
records an activity log plus a critical risk event. The legacy
`trading.failure.max_consecutive` setting is not read by the Go runtime yet. The
stale-tick guard uses a fixed 180-second floor (or interval + 30 seconds,
whichever is greater). The bot keeps its configured mode; a live bot is never
silently switched to paper. Reconciliation conflicts after a restart pause the
bot and require an explicit resume.

## Runtime commands

```bash
php artisan horizon            # alert and default-queue jobs only
php artisan schedule:work      # analytics and alert maintenance
php artisan migrate --force
php artisan config:show trading
```

In Docker, run Laravel commands inside the `horizon` and `scheduler` services.
The Go engine service runs the tick/order/backtest runtime; see
[docs/runtime.md](runtime.md).

## Opt-in CCXT testnet integration suite

The default test suite never contacts an exchange. A separate integration test places
and cancels a small limit order on Binance testnet when explicitly enabled.

```bash
CCXT_TESTNET=1 \
BINANCE_TESTNET_API_KEY=... \
BINANCE_TESTNET_API_SECRET=... \
BINANCE_TESTNET_SYMBOL=BTC/USDT \
BINANCE_TESTNET_AMOUNT=0.0001 \
composer test:testnet
```

`CCXT_TESTNET_SYMBOL` defaults to `BTC/USDT`; `CCXT_TESTNET_AMOUNT` defaults to
`0.0001` and is raised to the market minimum when necessary. The order price is
50% below the last price so it rests without filling, and the test cancels it
immediately. Use a testnet key with spot-trading permission and no withdrawal
permission. The suite skips itself unless `CCXT_TESTNET=1` and both credentials
are present.

The Go engine has its own opt-in proof for the private adapter it now owns:

```bash
BINANCE_TESTNET=1 \
BINANCE_TESTNET_API_KEY=... \
BINANCE_TESTNET_API_SECRET=... \
  go test -tags binance_testnet ./internal/exchange -run TestBinanceTestnetPlaceCancelReconcile -v
```

It places, looks up, reconciles, and cancels one resting Binance testnet order.
It hard-fails before any private request unless the keys are present and the
resolved base URL is `https://testnet.binance.vision`; it refuses
`ENGINE_EXCHANGE_BASE_URL` and production hosts. Default CI and verify never set
`BINANCE_TESTNET`. MAX remains fake-only in this change; there is no MAX testnet
or live suite.


## Numeric normalization and trading rules

CCXT values are normalized to plain decimal strings before they enter the
domain, including very small floats that PHP would otherwise render in
scientific notation. Before an order is placed, price and quantity are rounded
to the market's price and amount precision. Orders below the exchange minimum
amount or minimum notional are not sent: invalid-order skips aggregate into
`risk.invalid_order`, while a live sell capped by available base inventory below
the venue minimums is an expected deferral recorded as throttled
`order.sell_deferred` warning activity instead.
