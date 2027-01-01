# Tasks

## 1. Exchange venue trade retrieval

- [x] 1.1 Add a normalized venue `Trade` model and `OrderTrades(ctx, symbol, exchangeOrderID)` to `exchange.Client`, including optional fee amount so an explicit zero is distinguishable from omitted fee, and update the exchange-package fakes and wrappers (`countingClient`, `GuardedClient`, adapter wrappers) in the same task so `go test ./internal/exchange` compiles; verify with `cd engine && go test ./internal/exchange -run TestNonExistent`.
- [x] 1.2 Implement Binance trade lookup from `GET /api/v3/myTrades` filtered by order ID, mapping trade ID, order ID, side, price, quantity, commission, commission asset, and time; add parser tests for base-asset fees, quote-asset fees, explicit zero, missing fee asset, empty trade list, and malformed payloads; verify with `cd engine && go test ./internal/exchange -run Trade`.
- [x] 1.3 Return an explicit unsupported trade-lookup error from the MAX adapter and add adapter tests proving no base or quote fee asset is guessed; verify with `cd engine && go test ./internal/exchange`.
- [x] 1.4 Update all runtime exchange client test fakes and wrappers (`rulesCacheClient`, parity/fake clients, runtime test clients, integration fakes) to implement the new trade lookup; verify with `cd engine && go test ./internal/exchange ./internal/runtime -run TestNonExistent`.

## 2. Execution base-fee accounting

- [x] 2.1 Add `BaseFee` to `execution.Fill` and update `Portfolio.Apply` for buy and sell base-asset fees per `design.md`, keeping quote-fee behavior and third-asset record-only semantics; add table-driven unit tests covering net base received, exact buy average entry with existing base inventory, realized P&L at fill-price value on buys and average-entry cost on sells, fees paid at fill-price value, negative-inventory rejection, and third-asset no-op; verify with `cd engine && go test ./internal/execution`.
- [x] 2.2 Update `LiveFill` and `BuildLiveOrderChange` to classify fees against the bot's base and quote assets and pass `BaseFee`/`QuoteFee` to the kernel, removing the quote-only rule; update `live_fee_internal_test.go` with base, quote, empty-fee-currency record-only, and third-asset fee cases; verify with `cd engine && go test ./internal/runtime -run TestBuildLiveOrderChange`.
- [x] 2.3 Ensure paper/replay fill constructors leave `BaseFee` zero and extend parity coverage with a base-asset fee fill applied identically through the shared kernel; verify with `cd engine && go test ./internal/execution ./internal/runtime -run Parity`.

## 3. Idempotent live fill reconciliation from venue trades

- [x] 3.1 Extend live order application to accept venue trades and persist each trade as a fill keyed by an order-scoped deterministic fill ID combining the order's `client_order_id` and venue trade ID (for example `<client_order_id>-trade-<trade_id>`), inserting each trade once under the existing `(exchange, exchange_fill_id)` uniqueness; fail closed on an order that has legacy synthetic fills and now receives trade-sourced fills; add tests for one trade, multiple partial trades, duplicate trade replay, legacy mixed-ID conflict, and exact fee/fee-currency persistence; verify with `cd engine && go test ./internal/runtime -run 'Live|Fill'`.
- [x] 3.2 Update every live order snapshot application path — startup/periodic synchronization, cancel, operator cancel, placement response, and duplicate-ack adoption — to fetch venue trades before applying a newly filled quantity, leaving local filled quantity and inventory unchanged with backoff when trade lookup fails or returns no trade for a positive newly filled quantity; add fake-exchange tests for lookup failure, empty trade result, retry without duplicate fills, cancel-race fill, placement/duplicate-ack fill, and no fabricated fallback fee; verify with `cd engine && go test ./internal/runtime`.
- [x] 3.3 Remove cumulative-fee proration from the trade-sourced path while retaining configured-rate fallback only when the venue genuinely omits a fee; add tests for explicit zero, rebate, missing fee fallback, pre-upgrade legacy fill guard, and synchronization across engine restart; verify with `cd engine && go test ./internal/runtime -run 'Fee|Live'`.

## 4. Live sell quantity cap and rejection safety

- [x] 4.1 Bound live sell placement by the lesser of local unreserved base and a lazily fetched exchange free base upper bound, subtract sells placed earlier in the same batch, floor to venue amount step, re-check minimum amount and notional, and persist/submit the capped quantity; update an existing pending sell row to the capped quantity before retry; add unit tests for capping after a base-fee buy, flooring to step, minimum skip, batch reservations, and capped retry of an existing pending sell; verify with `cd engine && go test ./internal/runtime -run 'Sell|Place|Cap'`.
- [x] 4.2 Make balance-lookup failure fail closed for sells by deferring them without submitting an unbounded order, and record the skip/error consistently with existing order-sync failures; add a test proving no venue sell is sent; verify with `cd engine && go test ./internal/runtime`.
- [x] 4.3 Add a regression test for an insufficient-balance sell rejection proving the order is marked rejected, critical `risk.live_order_rejected` and `exchange.failure_threshold` events are recorded, the bot pauses with open orders canceled, and no phantom open order remains; verify with `cd engine && go test ./internal/runtime -run 'Insufficient|Reject'`.
- [x] 4.4 Run the full Go engine suite including PostgreSQL-backed live integration tests when `RUNTIME_TEST_DSN` is set; verify with `cd engine && go test ./...`.

## 5. Documentation and integration verification

- [x] 5.1 Update `docs/risk.md`, `docs/engine.md`, and `docs/exchanges.md` to describe venue trade fee retrieval, base-asset fee inventory/P&L rules, third-asset record-only behavior, and live sell quantity caps; verify docs-fixture tests (`RiskDocsTest`, `ExchangeDocsTest`) pass with the PostgreSQL test container.
- [x] 5.2 Run the full Go suite and PHP docs/feature tests affected by the changed docs, and run `openspec validate fix-live-base-asset-fee-accounting --strict`; verify all pass with no skipped failures (other than the documented opt-in testnet test).

## Workflow follow-up

- Archive the change after review and verification on the worktree branch.
- Before deploying the new image tag, stop all live bots and cancel or archive open live orders so no pre-upgrade partially filled order is reconciled under both legacy and trade-scoped fill identifiers.
- Merge only after review and verification, then release under a new image tag; do not re-enable live on the broken tag.
- Repeat all 11 Binance testnet drills on the exact new tag (including partial fill), hard-reset to a fresh production baseline, rebootstrap, run authoritative `live:preflight --pre-enable`, record a new named go-live decision, run final default preflight, then start a new canary.
