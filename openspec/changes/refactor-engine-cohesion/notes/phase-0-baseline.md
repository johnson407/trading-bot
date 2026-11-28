# Phase 0 baseline

Recorded on 2026-11-28 at commit `6d38ff7`.

## Toolchain and database

- Go: `golang:1.24-alpine` (the host has no Go toolchain; every command runs through Docker).
- Database: dedicated `trading_bot_bench` on the Compose PostgreSQL service, migrated from this worktree with `php artisan migrate --force`.
- Benchmarks: see `engine/BENCHMARKS.md`.

## Gates before deletion

`gofmt -l .` produced no output. `go vet ./...` passed. `go test ./...` passed for every package:

```text
ok  github.com/johnson407/trading-bot/engine
ok  github.com/johnson407/trading-bot/engine/internal/backtest
ok  github.com/johnson407/trading-bot/engine/internal/config
ok  github.com/johnson407/trading-bot/engine/internal/consumer
ok  github.com/johnson407/trading-bot/engine/internal/credentials
ok  github.com/johnson407/trading-bot/engine/internal/decimal
ok  github.com/johnson407/trading-bot/engine/internal/exchange
ok  github.com/johnson407/trading-bot/engine/internal/goldenfixture  [no test files]
ok  github.com/johnson407/trading-bot/engine/internal/grid
ok  github.com/johnson407/trading-bot/engine/internal/health
ok  github.com/johnson407/trading-bot/engine/internal/healthcheck
ok  github.com/johnson407/trading-bot/engine/internal/heartbeat
ok  github.com/johnson407/trading-bot/engine/internal/idempotency
ok  github.com/johnson407/trading-bot/engine/internal/marketdata
ok  github.com/johnson407/trading-bot/engine/internal/paperfill
ok  github.com/johnson407/trading-bot/engine/internal/plan
ok  github.com/johnson407/trading-bot/engine/internal/protocol
ok  github.com/johnson407/trading-bot/engine/internal/risk
ok  github.com/johnson407/trading-bot/engine/internal/runtime
ok  github.com/johnson407/trading-bot/engine/internal/strategy
ok  github.com/johnson407/trading-bot/engine/internal/tick
```

## Golden fixtures

The committed fixtures under `tests/golden/engine/` are the pre-deletion baseline:

- `backtest_replay.json`
- `backtest_sweep.json`
- `credentials_ciphertext.json`
- `grid_generation.json`
- `grid_sync.json`
- `paper_fills.json`
- `risk.json`
- `strategies.json`
- `tick_loop.json`

Do not regenerate these during Phase 1. The Phase 1 gate compares output against this set.

## Parity guard

`make -C engine parity` requires `RUNTIME_TEST_DSN` and fails without it. With a DSN it runs the parity-selected Go suite; the dedicated CI job `Engine parity` provisions PostgreSQL, exports the DSN, migrates, and runs the target.
