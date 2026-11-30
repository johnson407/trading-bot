package runtime_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

type snapshotTestMarket struct{}

func (snapshotTestMarket) Last(context.Context, string, string) (decimal.Decimal, error) {
	return decimal.MustParse("100"), nil
}

type snapshotTracer struct {
	statements atomic.Int64
}

func (t *snapshotTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	t.statements.Add(1)
	return ctx
}

func (t *snapshotTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func snapshotTestPool(t *testing.T) (*pgxpool.Pool, *snapshotTracer) {
	t.Helper()

	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("set RUNTIME_TEST_DSN to run the PostgreSQL runtime test")
	}
	tracer := &snapshotTracer{}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	config.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool, tracer
}

func snapshotTestUser(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()

	ctx := context.Background()
	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Scheduler snapshot test', $1, 'x', now(), now()) RETURNING id`,
		fmt.Sprintf("scheduler-snapshot-%d@example.test", time.Now().UnixNano()),
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM bots WHERE user_id = $1`, userID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	return userID
}

func snapshotTestBot(t *testing.T, pool *pgxpool.Pool, userID int64, name string, interval int, lastTick time.Time) int64 {
	t.Helper()

	var botID int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, quote_inventory, fee_rate, tick_interval_seconds,
		 last_tick_at, last_successful_tick_at, settings, created_at, updated_at)
		 VALUES ($1, $2, 'binance', 'BTC/USDT', 'simple-grid', 'paper', 'running', 'running',
		 '1000', '1000', '0', $3, $4, $4, '{}', now(), now())
		 RETURNING id`, userID, name, interval, lastTick,
	).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}

	return botID
}

func TestSchedulerPassUsesTwoSnapshotReads(t *testing.T) {
	pool, tracer := snapshotTestPool(t)
	userID := snapshotTestUser(t, pool)
	snapshotTestBot(t, pool, userID, "Snapshot bot", 3600, time.Now().UTC())

	ctx := context.Background()
	var running int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM bots WHERE status = 'running' AND deleted_at IS NULL`,
	).Scan(&running); err != nil {
		t.Fatalf("count running bots: %v", err)
	}
	if running != 1 {
		t.Fatalf("running bots = %d, want exactly the seeded bot; another test left bots behind", running)
	}

	store := postgres.New(pool)
	trading := runtime.New(pool, snapshotTestMarket{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		runtime.WithRuntimeStore(store), runtime.WithLiveStore(store))
	trading.SetAutoResumePendingForTest(false)

	before := tracer.statements.Load()
	trading.SchedulerPassForTest(ctx)
	after := tracer.statements.Load()
	if got := after - before; got != 2 {
		t.Fatalf("scheduler pass statements = %d, want 2", got)
	}

	before = tracer.statements.Load()
	symbols, err := trading.FeedSymbols(ctx)
	if err != nil {
		t.Fatalf("feed symbols: %v", err)
	}
	if extra := tracer.statements.Load() - before; extra != 0 {
		t.Fatalf("feed symbols issued %d extra statements", extra)
	}
	if len(symbols) != 1 || symbols[0] != "BTC/USDT" {
		t.Fatalf("feed symbols = %v, want [BTC/USDT]", symbols)
	}
}

func snapshotScheduler(t *testing.T, pool *pgxpool.Pool, now func() time.Time) *runtime.Runtime {
	t.Helper()

	store := postgres.New(pool)
	options := []runtime.Option{
		runtime.WithRuntimeStore(store),
		runtime.WithLiveStore(store),
	}
	if now != nil {
		options = append(options, runtime.WithNow(now))
	}
	trading := runtime.New(pool, snapshotTestMarket{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	trading.SetAutoResumePendingForTest(false)

	return trading
}

func TestSchedulerPassSnapshotRetriesStoppedBotCancellation(t *testing.T) {
	ctx, pool := reconcileTestPool(t)
	_, botID := insertReconcileFixture(t, ctx, pool, "stopped", "stopped", "paper")
	if _, err := pool.Exec(ctx, `UPDATE bots SET reconcile_pending = false WHERE id = $1`, botID); err != nil {
		t.Fatalf("clear reconcile flag: %v", err)
	}

	snapshotScheduler(t, pool, nil).SchedulerPassForTest(ctx)

	assertCount(t, pool,
		`SELECT count(*) FROM orders WHERE bot_id = $1 AND status IN ('pending','open','partially_filled')`,
		0, botID)
}

func TestSchedulerPassSnapshotPausesStaleBot(t *testing.T) {
	ctx, pool := reconcileTestPool(t)
	_, botID := insertReconcileFixture(t, ctx, pool, "running", "running", "paper")
	if _, err := pool.Exec(ctx,
		`UPDATE bots
		 SET reconcile_pending = false,
		     tick_interval_seconds = 3600,
		     last_tick_at = now() - interval '1 hour',
		     last_successful_tick_at = now() - interval '1 hour'
		 WHERE id = $1`,
		botID,
	); err != nil {
		t.Fatalf("make bot stale: %v", err)
	}

	clock := time.Now().UTC()
	trading := snapshotScheduler(t, pool, func() time.Time { return clock })
	trading.SchedulerPassForTest(ctx) // first pass only grants restart grace

	clock = clock.Add(2 * time.Hour)
	trading.SchedulerPassForTest(ctx)

	var status string
	var reason *string
	if err := pool.QueryRow(ctx,
		`SELECT status, pause_reason FROM bots WHERE id = $1`, botID,
	).Scan(&status, &reason); err != nil {
		t.Fatalf("read bot: %v", err)
	}
	if status != "paused" || reason == nil {
		t.Fatalf("status=%q pause_reason=%v, want paused with a reason", status, reason)
	}
	assertCount(t, pool,
		`SELECT count(*) FROM orders WHERE bot_id = $1 AND status IN ('pending','open','partially_filled')`,
		0, botID)
}

func TestSchedulerPassSnapshotDiscoversPausedLiveBot(t *testing.T) {
	ctx, pool := reconcileTestPool(t)
	_, botID := insertReconcileFixture(t, ctx, pool, "paused", "paused", "live")
	if _, err := pool.Exec(ctx, `UPDATE bots SET reconcile_pending = false WHERE id = $1`, botID); err != nil {
		t.Fatalf("clear reconcile flag: %v", err)
	}

	store := postgres.New(pool)
	dispatch, err := store.DispatchSnapshot(ctx)
	if err != nil {
		t.Fatalf("dispatch snapshot: %v", err)
	}
	found := false
	for _, id := range dispatch.LiveBotIDs {
		if id == botID {
			found = true
		}
	}
	if !found {
		t.Fatalf("paused live bot %d missing from live ids %v", botID, dispatch.LiveBotIDs)
	}

	snapshotScheduler(t, pool, nil).SchedulerPassForTest(ctx)
	assertBotState(t, pool, botID, "paused", "paused")
}

func TestSchedulerPassSnapshotDispatchesBotReconciledToRunning(t *testing.T) {
	ctx, pool := reconcileTestPool(t)
	_, botID := insertReconcileFixture(t, ctx, pool, "idle", "running", "paper")
	var before time.Time
	if err := pool.QueryRow(ctx,
		`UPDATE bots
		 SET tick_interval_seconds = 1,
		     last_tick_at = now() - interval '1 hour',
		     last_successful_tick_at = NULL
		 WHERE id = $1
		 RETURNING last_tick_at`,
		botID,
	).Scan(&before); err != nil {
		t.Fatalf("make bot due: %v", err)
	}

	snapshotScheduler(t, pool, nil).SchedulerPassForTest(ctx)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var status string
		var last *time.Time
		if err := pool.QueryRow(ctx,
			`SELECT status, last_tick_at FROM bots WHERE id = $1`, botID,
		).Scan(&status, &last); err != nil {
			t.Fatalf("read bot: %v", err)
		}
		if status == "running" && last != nil && last.After(before) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}

	t.Fatalf("bot reconciled to running was not dispatched in the same pass")
}

func TestSchedulerSnapshotDispatchLatency(t *testing.T) {
	pool, _ := snapshotTestPool(t)
	userID := snapshotTestUser(t, pool)
	for index := 0; index < 10; index++ {
		snapshotTestBot(t, pool, userID, fmt.Sprintf("Due bot %d", index), 1, time.Now().UTC().Add(-5*time.Second))
	}

	store := postgres.New(pool)
	ctx := context.Background()
	dispatch, err := store.DispatchSnapshot(ctx)
	if err != nil {
		t.Fatalf("dispatch snapshot: %v", err)
	}
	if len(dispatch.DueBotIDs) != 10 {
		t.Fatalf("due bots = %d, want 10", len(dispatch.DueBotIDs))
	}

	const samples = 200
	latencies := make([]time.Duration, 0, samples)
	for index := 0; index < samples; index++ {
		started := time.Now()
		if _, err := store.ReconcileSnapshot(ctx); err != nil {
			t.Fatalf("reconcile snapshot: %v", err)
		}
		if _, err := store.DispatchSnapshot(ctx); err != nil {
			t.Fatalf("dispatch snapshot: %v", err)
		}
		latencies = append(latencies, time.Since(started))
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := latencies[len(latencies)/2]
	p95 := latencies[int(float64(len(latencies))*0.95)-1]
	t.Logf("snapshot dispatch latency: p50=%s p95=%s max=%s", p50, p95, latencies[len(latencies)-1])
}
