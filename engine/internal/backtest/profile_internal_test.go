package backtest

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

// TestNearCapProfile measures peak memory for a maximum-size replay. It is a
// manual measurement gate, not a regression test:
//
//	BACKTEST_PROFILE=1 BACKTEST_PROFILE_MODE=engine go test ./internal/backtest -run TestNearCapProfile -v
//	BACKTEST_PROFILE=1 BACKTEST_PROFILE_MODE=helper BACKTEST_TEST_DSN=... go test ...
//	BACKTEST_PROFILE=1 BACKTEST_PROFILE_MODE=cold BACKTEST_TEST_DSN=... go test ...
//	BACKTEST_PROFILE=1 BACKTEST_PROFILE_MODE=warm BACKTEST_TEST_DSN=... go test ...
//
// Compile the test binary and run it under /usr/bin/time -v to cross-check the
// in-process VmHWM reading.
func TestNearCapProfile(t *testing.T) {
	if os.Getenv("BACKTEST_PROFILE") == "" {
		t.Skip("set BACKTEST_PROFILE=1 to run the near-cap replay profile")
	}

	count := nearCapCount(t)
	mode := os.Getenv("BACKTEST_PROFILE_MODE")
	if mode == "" {
		mode = "engine"
	}

	configuration := benchmarkConfiguration()
	configuration.Symbol = "PROFILE/USDT"
	configuration.StrategyConfiguration["levels_per_side"] = 10
	configuration.StartAt = time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	configuration.EndAt = configuration.StartAt.Add(time.Duration(count) * 15 * time.Minute)
	engine := NewEngine(WithMaxFills(1000000))

	switch mode {
	case "engine":
		candles := benchmarkLongCandles(configuration, count)
		reportProfile(t, "after-build", count)
		started := time.Now()
		result, err := engine.Run(configuration, candles, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		replayMs := time.Since(started).Milliseconds()
		reportProfile(t, "after-replay", count)
		t.Logf("PROFILE mode=engine candles=%d fills=%d processed=%d replay_ms=%d", count, len(result.Fills), result.Metrics.CandlesProcessed, replayMs)
	case "concurrent":
		dsn := os.Getenv("BACKTEST_TEST_DSN")
		if dsn == "" {
			t.Skip("set BACKTEST_TEST_DSN to profile database-backed modes")
		}
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		var userID int64
		defer func() {
			if userID != 0 {
				if _, err := pool.Exec(context.Background(), `DELETE FROM bots WHERE user_id = $1`, userID); err != nil {
					t.Logf("cleanup bots: %v", err)
				}
				if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID); err != nil {
					t.Logf("cleanup user: %v", err)
				}
			}
			pool.Close()
		}()
		if err := pool.QueryRow(ctx,
			`INSERT INTO users (name, email, password, created_at, updated_at)
			 VALUES ('Profile concurrent', $1, 'x', now(), now())
			 RETURNING id`,
			fmt.Sprintf("profile-concurrent-%d@example.test", time.Now().UnixNano()),
		).Scan(&userID); err != nil {
			t.Fatalf("insert user: %v", err)
		}
		for index := 0; index < 10; index++ {
			if _, err := pool.Exec(ctx,
				`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
				 capital_allocation, quote_inventory, fee_rate, tick_interval_seconds, last_tick_at, settings, created_at, updated_at)
				 VALUES ($1, $2, 'binance', 'BTC/USDT', 'simple-grid', 'paper', 'running', 'running',
				 '1000', '1000', 0, 1, now() - interval '5 seconds', '{}', now(), now())`,
				userID, fmt.Sprintf("Profile bot %d", index),
			); err != nil {
				t.Fatalf("insert bot %d: %v", index, err)
			}
		}

		candles := benchmarkLongCandles(configuration, count)
		reportProfile(t, "after-build", count)
		runtimeStore := postgres.New(pool)
		started := time.Now()
		done := make(chan error, 1)
		go func() {
			_, runErr := engine.Run(configuration, candles, nil)
			done <- runErr
		}()

		var latencies []time.Duration
		for {
			select {
			case runErr := <-done:
				if runErr != nil {
					t.Fatalf("run: %v", runErr)
				}
				replayMs := time.Since(started).Milliseconds()
				sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
				samples := len(latencies)
				if samples == 0 {
					t.Logf("PROFILE mode=concurrent candles=%d replay_ms=%d samples=0 (replay finished before the first due read)", count, replayMs)

					return
				}
				p50 := latencies[samples/2]
				p95 := latencies[int(math.Ceil(float64(samples)*0.95))-1]
				t.Logf(
					"PROFILE mode=concurrent candles=%d replay_ms=%d samples=%d due_read_p50_ms=%.1f due_read_p95_ms=%.1f due_read_max_ms=%.1f bots=10",
					count, replayMs, samples,
					float64(p50)/float64(time.Millisecond),
					float64(p95)/float64(time.Millisecond),
					float64(latencies[samples-1])/float64(time.Millisecond),
				)
				return
			default:
			}

			readStarted := time.Now()
			ids, readErr := runtimeStore.DueBotIDs(ctx)
			if readErr != nil {
				t.Fatalf("due bots: %v", readErr)
			}
			if len(ids) != 10 {
				t.Fatalf("due bots = %d, want 10", len(ids))
			}
			latencies = append(latencies, time.Since(readStarted))
			time.Sleep(10 * time.Millisecond)
		}
	case "helper":
		dsn := os.Getenv("BACKTEST_TEST_DSN")
		if dsn == "" {
			t.Skip("set BACKTEST_TEST_DSN to profile database-backed modes")
		}
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		defer pool.Close()
		cleanup := func() {
			_, _ = pool.Exec(context.Background(),
				`DELETE FROM market_candles WHERE exchange=$1 AND symbol=$2`,
				configuration.Exchange, configuration.Symbol)
		}
		cleanup()
		defer cleanup()

		store := NewStore(pool, engine, 0, nil).WithCandleFetcher(profileFetcher{count: count})
		candles, err := store.loadOrFetchCandles(ctx, configuration)
		if err != nil {
			t.Fatalf("load or fetch: %v", err)
		}
		if len(candles) != count {
			t.Fatalf("loaded %d candles, want %d", len(candles), count)
		}
		reportProfile(t, "after-helper", count)
		started := time.Now()
		result, err := engine.Run(configuration, candles, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		replayMs := time.Since(started).Milliseconds()
		reportProfile(t, "after-replay", count)
		t.Logf("PROFILE mode=helper candles=%d fills=%d processed=%d replay_ms=%d", count, len(result.Fills), result.Metrics.CandlesProcessed, replayMs)
	case "cold", "warm":
		dsn := os.Getenv("BACKTEST_TEST_DSN")
		if dsn == "" {
			t.Skip("set BACKTEST_TEST_DSN to profile database-backed modes")
		}
		ctx := context.Background()
		pool, err := pgxpool.New(ctx, dsn)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		defer pool.Close()
		cleanup := func() {
			_, _ = pool.Exec(context.Background(),
				`DELETE FROM market_candles WHERE exchange=$1 AND symbol=$2`,
				configuration.Exchange, configuration.Symbol)
		}
		cleanup()
		defer cleanup()

		store := NewStore(pool, engine, 0, nil)
		if mode == "cold" {
			fetched := benchmarkLongCandles(configuration, count)
			reportProfile(t, "after-fetch", count)
			if err := store.persistCandles(ctx, configuration, fetched); err != nil {
				t.Fatalf("persist: %v", err)
			}
			reportProfile(t, "after-persist", count)
			candles, err := store.LoadCandles(ctx, configuration)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if len(candles) != count {
				t.Fatalf("loaded %d candles, want %d", len(candles), count)
			}
			reportProfile(t, "after-reload", count)
			started := time.Now()
			result, err := engine.Run(configuration, candles, nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			replayMs := time.Since(started).Milliseconds()
			reportProfile(t, "after-replay", count)
			t.Logf("PROFILE mode=cold candles=%d fills=%d processed=%d replay_ms=%d", count, len(result.Fills), result.Metrics.CandlesProcessed, replayMs)
			return
		}

		if err := store.persistCandles(ctx, configuration, benchmarkLongCandles(configuration, count)); err != nil {
			t.Fatalf("seed: %v", err)
		}
		reportProfile(t, "after-seed", count)
		candles, err := store.LoadCandles(ctx, configuration)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if len(candles) != count {
			t.Fatalf("loaded %d candles, want %d", len(candles), count)
		}
		reportProfile(t, "after-reload", count)
		started := time.Now()
		result, err := engine.Run(configuration, candles, nil)
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		replayMs := time.Since(started).Milliseconds()
		reportProfile(t, "after-replay", count)
		t.Logf("PROFILE mode=warm candles=%d fills=%d processed=%d replay_ms=%d", count, len(result.Fills), result.Metrics.CandlesProcessed, replayMs)
	default:
		t.Fatalf("unknown BACKTEST_PROFILE_MODE %q", mode)
	}
}

func nearCapCount(t *testing.T) int {
	t.Helper()
	raw := os.Getenv("BACKTEST_PROFILE_CANDLES")
	if raw == "" {
		return 200000
	}
	count, err := strconv.Atoi(raw)
	if err != nil || count <= 0 {
		t.Fatalf("invalid BACKTEST_PROFILE_CANDLES %q", raw)
	}
	return count
}

func reportProfile(t *testing.T, phase string, candles int) {
	t.Helper()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	t.Logf(
		"PROFILE phase=%s candles=%d heap_alloc_mb=%.1f heap_sys_mb=%.1f total_alloc_mb=%.1f vm_hwm_mb=%.1f",
		phase,
		candles,
		float64(stats.HeapAlloc)/(1<<20),
		float64(stats.HeapSys)/(1<<20),
		float64(stats.TotalAlloc)/(1<<20),
		float64(vmHWM())/(1<<20),
	)
}

func vmHWM() uint64 {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return 0
			}
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				return 0
			}
			return kb * 1024
		}
	}
	return 0
}

type profileFetcher struct {
	count int
}

func (f profileFetcher) Fetch(_ context.Context, configuration Configuration) ([]Candle, error) {
	return benchmarkLongCandles(configuration, f.count), nil
}
