# Tasks

## 1. Snapshot reader and cache

- [x] 1.1 Add `AccountSnapshot`, `AccountMarket`, and `AccountBalance` value objects using decimal strings, plus an `ExchangeAccountReader` contract that accepts an `ExchangeCredential`; keep min amount/notional nullable and expose testnet and capture time.
- [x] 1.2 Implement `CcxtExchangeAccountReader`: extract shared `exchangeOptions()`/`precisionToDecimals()` helpers, use `Number::decimalString()`, filter active spot markets, cap at `max_markets`, and map permission/rate-limit failures to sanitized unavailable results.
- [x] 1.3 Add the snapshot cache/service: store entries for the 300-second stale cap, derive freshness from `captured_at + 30 seconds`, attempt at most one refresh per 10-second cooldown with `retry_after_seconds`, include credential `updated_at` in the key, purge on save/delete, return markets with balances explicitly unavailable when only the balance read fails, and use the named `account-snapshot` limiter.

## 2. Delivery and create page

- [x] 2.1 Add `GET exchange-credentials/{credential}/account-snapshot` and `POST .../refresh` with auth, verified email, throttle, and controller `authorize('view', $credential)`; pass owner credentials `[{id, exchange, testnet}]` to the create page, attach only a cached snapshot for the default exchange as an optional Inertia prop, render without a private exchange call on a cold cache, and expose no keys or secrets.
- [x] 2.2 Update `Create.vue` to offer snapshot symbols only when usable and not source-locked, keep manual `BASE/QUOTE` entry, show capture time, stale/unavailable/partial/truncated state, label balances as whole-account, label testnet credentials as sandbox funds, and state the one-live-bot-per-credential and shared-wallet context. Prefill capital only for live mode using the selected quote asset and the configured reserve formula. Track the page-owned prefill so switching back to paper restores the previous paper/source value only while it is untouched, and never revert typed value. Use `formatMoney()` for display and `submittedMoney()` to preserve the raw amount; never overwrite user-edited or backtest-derived capital.
- [x] 2.3 Preserve the plan evaluator and `LiveModeGuard` as the authorities; assert that snapshot data and browser-supplied balances cannot bypass plan validation, live gate, credential, or balance checks.

## 3. Tests and documentation

- [x] 3.1 Add unit, feature, and JS tests: owner/non-owner, owner-only credential-list props with no secrets, snapshot payload and debug logs contain no key, secret, passphrase, or raw exchange body, cold cache without private call, cold cache plus active cooldown, cache/cooldown/stale/unavailable, partial snapshot, credential rotation/deletion, truncation, null minimums, whole-account and testnet-label rendering, live prefill arithmetic (`1000`, 2% -> `980.00`), paper no prefill, live-to-paper untouched restore, missing quote balance, source/user overrides, manual symbol fallback, money display/raw submit, and plan/live guard precedence.
- [x] 3.2 Update `docs/exchanges.md` and `docs/dashboard.md` with the new `trading.account_snapshot.*` keys, read-only versus trade permissions, withdrawals-disabled rule, whole-account and one-live-bot context, testnet/sandbox labels, cache/cooldown/stale behavior, preserve arithmetic, and route/feature-test names; extend `ExchangeDocsTest` and `DashboardDocsTest` accordingly.

## 4. Integration verification

- [x] 4.1 Run the full PHP suite, frontend build, JS unit tests, PHPStan, Pint, and `openspec validate add-exchange-account-snapshot --strict`; record the exact commands and results.

## Verification record

Date: 2026-11-29. No commit was created.

### Go plan server for the PHP suite

Started from this worktree so the suite uses the real evaluator:

```bash
docker run -d --name trading-bot-plan-test --network trading-bot_default \
  -v "$PWD:/src" -w /src/engine \
  -e GOCACHE=/tmp/go-cache -e GOMODCACHE=/tmp/go-mod \
  -e ENGINE_LISTEN_ADDR=:18080 \
  golang:1.24-alpine go run . plan-server
```

Health check: `GET http://trading-bot-plan-test:18080/livez` returned ready.

### Full PHP suite

```bash
docker run --rm --network trading-bot_default \
  -v "$PWD:/var/www/html" \
  -v /home/johnson/Repos/trading-bot/vendor:/var/www/html/vendor \
  -v /home/johnson/Repos/trading-bot/.env:/var/www/html/.env:ro \
  -w /var/www/html \
  -e APP_ENV=testing -e DB_DATABASE=trading_bot_test_snapshot -e DB_HOST=trading-bot-postgres-1 \
  -e DB_USERNAME=postgres -e DB_PASSWORD=secret \
  -e CACHE_STORE=array -e QUEUE_CONNECTION=sync -e SESSION_DRIVER=array -e CONCURRENCY_DRIVER=sync \
  -e ENGINE_PLAN_URL=http://trading-bot-plan-test:18080 \
  --entrypoint composer trading-bot-app:latest test
```

Result: **1 skipped, 828 passed (5788 assertions)** in 65.43s. The dedicated
`trading_bot_test_snapshot` database was used because an unrelated change was
running its own suite concurrently against the shared `trading_bot_test`
database. `CcxtTestnetTest` remained skipped as expected.

### Frontend build and JS unit tests

```bash
docker run --rm -v "$PWD:/var/www/html" \
  -v /home/johnson/Repos/trading-bot/node_modules:/var/www/html/node_modules \
  -v /home/johnson/Repos/trading-bot/vendor:/var/www/html/vendor \
  -w /var/www/html node:22-alpine npm run build
npm run test:js
```

Result: Vite production build succeeded (`✓ built in 5.55s`); **53 JS tests
passed, 0 failed**. The Node image is used in this worktree because host
`node_modules` lives in the primary checkout.

### Static analysis and formatting

```bash
docker run --rm --network trading-bot_default \
  -v "$PWD:/var/www/html" \
  -v /home/johnson/Repos/trading-bot/vendor:/var/www/html/vendor \
  -v /home/johnson/Repos/trading-bot/.env:/var/www/html/.env:ro \
  -w /var/www/html \
  --entrypoint php trading-bot-app:latest vendor/bin/phpstan analyse --memory-limit=1G --no-progress

docker run --rm -v "$PWD:/var/www/html" \
  -v /home/johnson/Repos/trading-bot/vendor:/var/www/html/vendor \
  -w /var/www/html \
  --entrypoint php trading-bot-app:latest vendor/bin/pint <changed PHP files>
```

Result: PHPStan **no errors**; Pint **PASS** on all 24 changed PHP files (one
initial `ordered_imports` fix in `AppServiceProvider.php`).

### Change validation and whitespace

```bash
openspec validate add-exchange-account-snapshot --strict
git diff --check
```

Result: change is **valid**; `git diff --check` exited **0** with no whitespace
errors.


## Workflow follow-up

- Request review of the reader, cache, endpoints, create page, and specs before merging.
- Archive the change with the OpenSpec archive skill after review and verification.
