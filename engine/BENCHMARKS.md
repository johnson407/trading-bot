# Engine benchmarks

Baseline recorded for the `refactor-engine-cohesion` change at commit
`6d38ff7` on 2026-11-28. All numbers come from the pinned `golang:1.24-alpine`
image on an 11th Gen Intel Core i7-11370H (8 logical CPUs).

Run the suite from the repository root:

```bash
make -C engine bench
```

PostgreSQL-backed cases need `RUNTIME_TEST_DSN`; without it they skip and the
pure cases still run. To exercise them locally against the Compose database:

```bash
RUNTIME_TEST_DSN='postgres://postgres:secret@postgres:5432/trading_bot_bench?sslmode=disable' \
  make -C engine bench DOCKER_NETWORK=trading-bot_default
```

The count metrics are the point of the baseline: a change that reduces the
statement count or the per-cancel credential/client work should show it here
even when wall-clock timing is noisy.

## Pure hot paths

Command: `go test -run '^$' -bench . -benchmem -benchtime=100x` for the
backtest, market-data, paper-fill, decimal, and strategy packages.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkRunOneCandle` | 111,664 | 30,795 | 1,051 |
| `BenchmarkApplyMessageTrade` | 10,744 | 1,552 | 36 |
| `BenchmarkApplyMessageBookTicker` | 6,141 | 1,296 | 29 |
| `BenchmarkQualifyingFills` (100 orders) | 332,710 | 309,081 | 10,958 |
| `BenchmarkArithmetic` | 2,528 | 1,464 | 54 |
| `BenchmarkBuildLevelsArithmetic` (100 levels) | 402,575 | 326,764 | 9,934 |
| `BenchmarkBuildLevelsGeometric` (100 levels) | 1,485,747 | 1,365,031 | 45,392 |

## PostgreSQL-backed paths

Command: `go test -run '^$' -bench 'BenchmarkPaperTick|BenchmarkTenOrderCancel|BenchmarkPersistCandles' -benchmem -benchtime=5x`
against a migrated `trading_bot_bench` database.

| Benchmark | ns/op | statements/op | credential-loads/op | client-constructions/op | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkPaperTick` (grid creation + 2 orders) | 24,164,271 | 37 | - | - | 101,636 | 2,555 |
| `BenchmarkTenOrderCancel` | 24,648,087 | 62 | 10 | 10 | 65,336 | 1,688 |
| `BenchmarkPersistCandles` (100 candles) | 96,045,885 | - | - | - | 58,676 | 2,815 |

`BenchmarkPersistCandles` is 100 single-row upserts per operation, about 0.96 ms
per candle on this host. `BenchmarkTenOrderCancel` confirms the Phase 2 target:
the current path loads credentials and constructs a client once per order.

## Phase 5 gate

Recorded at the Phase 5 gate on 2026-11-29 with the same image, host, and
commands as the baseline. Wall-clock timings move a little between runs; the
statement, credential-load, and client-construction counts are the stable
signals.

| Benchmark | Phase 0 | Phase 5 | Change |
| --- | ---: | ---: | ---: |
| `BenchmarkRunOneCandle` | 111,664 ns, 1,051 allocs | 41,126 ns, 504 allocs | -63% time, -52% allocs |
| `BenchmarkApplyMessageTrade` | 10,744 ns, 36 allocs | 2,669 ns, 12 allocs | -75% time, -67% allocs |
| `BenchmarkArithmetic` | 2,528 ns, 54 allocs | 1,987 ns, 35 allocs | -21% time, -35% allocs |
| `BenchmarkBuildLevelsArithmetic` | 402,575 ns, 9,934 allocs | 171,384 ns, 4,108 allocs | -57% time, -59% allocs |
| `BenchmarkBuildLevelsGeometric` | 1,485,747 ns, 45,392 allocs | 155,275 ns, 3,545 allocs | -90% time, -92% allocs |
| `BenchmarkPaperTick` | 24,164,271 ns, 37 statements | 25,677,353 ns, 36 statements | one fewer statement |
| `BenchmarkTenOrderCancel` | 62 statements, 10 credential loads, 10 client constructions | 62 statements, 1 credential load, 1 client construction | client reused |
| `BenchmarkPersistCandles` (100 candles) | 96,045,885 ns | 5,620,069 ns | -94% time |

`BenchmarkQualifyingFills` is gone because that matcher was replaced by the
shared execution kernel in Phase 3. `BenchmarkApplyMessageBookTicker` still
exists but now measures an ignored frame, since the feed no longer subscribes
to book tickers.

## Re-recording

Re-run the two commands above, update the table, and keep the previous baseline
for comparison when a phase gate asks for a delta. Do not regenerate golden
fixtures as part of a benchmark run.
