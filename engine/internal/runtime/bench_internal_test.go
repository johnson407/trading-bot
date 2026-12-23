package runtime

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

type benchMarket struct {
	price decimal.Decimal
}

func (m benchMarket) Last(context.Context, string, string) (decimal.Decimal, error) {
	return m.price, nil
}

type benchTracer struct {
	statements int
}

func (t *benchTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	t.statements++
	return ctx
}

func (t *benchTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func benchPool(b *testing.B) (*pgxpool.Pool, *benchTracer) {
	b.Helper()

	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		b.Skip("set RUNTIME_TEST_DSN to run PostgreSQL-backed runtime benchmarks")
	}

	tracer := &benchTracer{}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		b.Fatalf("parse dsn: %v", err)
	}
	config.ConnConfig.Tracer = tracer

	pool, err := pgxpool.NewWithConfig(b.Context(), config)
	if err != nil {
		b.Fatalf("connect: %v", err)
	}
	b.Cleanup(pool.Close)

	return pool, tracer
}

func benchUser(b *testing.B, pool *pgxpool.Pool) int64 {
	b.Helper()

	email := fmt.Sprintf("engine-bench-%d@example.test", time.Now().UnixNano())
	var userID int64
	if err := pool.QueryRow(b.Context(),
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Engine benchmark', $1, 'x', now(), now())
		 RETURNING id`, email).Scan(&userID); err != nil {
		b.Fatalf("insert user: %v", err)
	}
	b.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	return userID
}

func benchPaperBot(b *testing.B, pool *pgxpool.Pool, userID int64) int64 {
	b.Helper()

	var botID int64
	if err := pool.QueryRow(b.Context(),
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, quote_inventory, fee_rate, tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Paper benchmark', 'binance', 'BTC/USDT', 'simple-grid', 'paper', 'running', 'running',
		 '1000', '1000', '0', 1, '{}', now(), now())
		 RETURNING id`, userID).Scan(&botID); err != nil {
		b.Fatalf("insert paper bot: %v", err)
	}

	return botID
}

func insertBenchGridConfig(b *testing.B, pool *pgxpool.Pool, botID int64) {
	b.Helper()

	if _, err := pool.Exec(b.Context(),
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, state_version, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, 1, now(), now())`,
		botID,
		`{"center_price":"100","levels_per_side":2,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.1"}`,
	); err != nil {
		b.Fatalf("insert strategy config: %v", err)
	}
}

func resetPaperBot(b *testing.B, pool *pgxpool.Pool, botID int64) {
	b.Helper()

	ctx := b.Context()
	for _, statement := range []string{
		`DELETE FROM fills WHERE bot_id = $1`,
		`DELETE FROM orders WHERE bot_id = $1`,
		`DELETE FROM grid_levels WHERE grid_id IN (SELECT id FROM grids WHERE bot_id = $1)`,
		`DELETE FROM grids WHERE bot_id = $1`,
		`DELETE FROM activity_logs WHERE bot_id = $1`,
		`DELETE FROM strategy_configs WHERE bot_id = $1`,
	} {
		if _, err := pool.Exec(ctx, statement, botID); err != nil {
			b.Fatalf("reset %q: %v", statement, err)
		}
	}

	if _, err := pool.Exec(ctx,
		`UPDATE bots SET status='running', desired_status='running', base_inventory='0', quote_inventory='1000',
		       average_entry_price='0', realized_pnl='0', fees_paid='0', last_tick_at=NULL,
		       last_successful_tick_at=NULL, last_error=NULL, settings='{}'::jsonb WHERE id=$1`,
		botID,
	); err != nil {
		b.Fatalf("reset bot: %v", err)
	}

	insertBenchGridConfig(b, pool, botID)
}

func BenchmarkPaperTick(b *testing.B) {
	pool, tracer := benchPool(b)
	userID := benchUser(b, pool)
	botID := benchPaperBot(b, pool, userID)
	resetPaperBot(b, pool, botID)

	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	options := []Option{}
	if testTickStoreFactory != nil {
		options = append(options, WithTickStore(testTickStoreFactory(pool)))
	}
	rt := New(pool, benchMarket{price: decimal.MustParse("100")}, logger, options...)
	ctx := b.Context()

	if err := rt.TickBot(ctx, botID); err != nil {
		b.Fatalf("warm-up tick: %v", err)
	}

	statements := 0
	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		b.StopTimer()
		resetPaperBot(b, pool, botID)
		tracer.statements = 0
		b.StartTimer()

		if err := rt.TickBot(ctx, botID); err != nil {
			b.Fatalf("tick: %v", err)
		}

		b.StopTimer()
		statements += tracer.statements
		b.StartTimer()
	}
	b.ReportMetric(float64(statements)/float64(b.N), "statements/op")
}

type benchClient struct {
	credentialLoads     int
	clientConstructions int
}

func (c *benchClient) Exchange() string { return "binance" }

func (c *benchClient) PlaceLimit(context.Context, exchange.PlaceRequest) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (c *benchClient) Cancel(_ context.Context, _, exchangeOrderID, clientOrderID string) (exchange.Order, error) {
	return exchange.Order{
		ExchangeOrderID: exchangeOrderID,
		ClientOrderID:   clientOrderID,
		Status:          exchange.StatusCanceled,
		Side:            exchange.SideBuy,
		Price:           decimal.MustParse("100"),
		Quantity:        decimal.MustParse("0.1"),
		FilledQuantity:  decimal.Zero(),
	}, nil
}

func (c *benchClient) Order(context.Context, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (c *benchClient) OrderByClientID(context.Context, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (c *benchClient) OpenOrders(context.Context, string) ([]exchange.Order, error) {
	return nil, nil
}

func (c *benchClient) OrderTrades(context.Context, string, string) ([]exchange.Trade, error) {
	return nil, nil
}

func (c *benchClient) Rules(context.Context, string) (exchange.Rules, error) {
	return exchange.Rules{}, nil
}

func (c *benchClient) Balances(context.Context) ([]exchange.Balance, error) {
	return nil, nil
}

func benchLiveBotWithOrders(b *testing.B, pool *pgxpool.Pool, userID int64) int64 {
	b.Helper()

	var botID int64
	if err := pool.QueryRow(b.Context(),
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, quote_inventory, fee_rate, tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Live benchmark', 'binance', 'BTC/USDT', 'simple-grid', 'live', 'running', 'running',
		 '1000', '1000', '0', 1, '{}', now(), now())
		 RETURNING id`, userID).Scan(&botID); err != nil {
		b.Fatalf("insert live bot: %v", err)
	}

	for index := 0; index < 10; index++ {
		if _, err := pool.Exec(b.Context(),
			`INSERT INTO orders (bot_id, client_order_id, exchange_order_id, mode, side, type, price, quantity,
			 filled_quantity, status, opened_at, created_at, updated_at)
			 VALUES ($1, $2, $3, 'live', 'buy', 'limit', '100', '0.1', '0', 'open', now(), now(), now())`,
			botID, fmt.Sprintf("bench-%d", index), fmt.Sprintf("ex-%d", index),
		); err != nil {
			b.Fatalf("insert order: %v", err)
		}
	}

	return botID
}

func resetBenchOrders(b *testing.B, pool *pgxpool.Pool, botID int64) {
	b.Helper()

	if _, err := pool.Exec(b.Context(),
		`UPDATE orders SET status='open', closed_at=NULL, filled_quantity='0', exchange_order_id='ex-' || id
		 WHERE bot_id=$1`, botID); err != nil {
		b.Fatalf("reset orders: %v", err)
	}
}

func BenchmarkTenOrderCancel(b *testing.B) {
	pool, tracer := benchPool(b)
	userID := benchUser(b, pool)
	botID := benchLiveBotWithOrders(b, pool, userID)

	client := &benchClient{}
	clients := NewClientCache(
		func(context.Context, *Bot) (string, error) { return "bench", nil },
		func(context.Context, *Bot) (exchange.Client, error) {
			client.credentialLoads++
			client.clientConstructions++

			return client, nil
		},
	)
	rt := New(pool, benchMarket{price: decimal.MustParse("100")},
		slog.New(slog.NewTextHandler(discardWriter{}, nil)),
		WithLiveTrading(true),
		WithLiveClients(clients.Client),
	)
	ctx := b.Context()

	credentialLoads := 0
	clientConstructions := 0
	statements := 0
	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		b.StopTimer()
		resetBenchOrders(b, pool, botID)
		clients.Forget(botID)
		client.credentialLoads = 0
		client.clientConstructions = 0
		tracer.statements = 0
		b.StartTimer()

		if _, err := rt.cancelOpenOrders(ctx, nil, userID, botID, "benchmark"); err != nil {
			b.Fatalf("cancel: %v", err)
		}

		b.StopTimer()
		credentialLoads += client.credentialLoads
		clientConstructions += client.clientConstructions
		statements += tracer.statements
		b.StartTimer()
	}

	b.ReportMetric(float64(credentialLoads)/float64(b.N), "credential-loads/op")
	b.ReportMetric(float64(clientConstructions)/float64(b.N), "client-constructions/op")
	b.ReportMetric(float64(statements)/float64(b.N), "statements/op")
}

func benchSchedulerRuntime(b *testing.B, pool *pgxpool.Pool) *Runtime {
	b.Helper()

	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	options := []Option{}
	if testRuntimeStoreFactory != nil {
		options = append(options, WithRuntimeStore(testRuntimeStoreFactory(pool)))
	}
	rt := New(pool, benchMarket{price: decimal.MustParse("100")}, logger, options...)
	rt.autoResumePending = false

	return rt
}

func benchStableRunningBots(b *testing.B, pool *pgxpool.Pool, count int) {
	b.Helper()

	userID := benchUser(b, pool)
	b.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM bots WHERE user_id = $1`, userID); err != nil {
			b.Logf("cleanup bots: %v", err)
		}
	})
	for index := 0; index < count; index++ {
		botID := benchPaperBot(b, pool, userID)
		if _, err := pool.Exec(b.Context(),
			`UPDATE bots SET name = $2, tick_interval_seconds = 3600,
			        last_tick_at = now(), last_successful_tick_at = now()
			 WHERE id = $1`, botID, fmt.Sprintf("Scheduler benchmark %d", index),
		); err != nil {
			b.Fatalf("stabilize bot: %v", err)
		}
	}
}

func benchmarkSchedulerPass(b *testing.B, bots int) {
	pool, tracer := benchPool(b)
	rt := benchSchedulerRuntime(b, pool)
	if bots > 0 {
		benchStableRunningBots(b, pool, bots)
	}
	ctx := b.Context()

	// Warm the snapshot path and any first-pass state before counting.
	rt.SchedulerPassForTest(ctx)

	statements := 0
	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		before := tracer.statements
		rt.SchedulerPassForTest(ctx)
		statements += tracer.statements - before
	}
	perPass := float64(statements) / float64(b.N)
	b.ReportMetric(perPass, "statements/op")
	b.ReportMetric(perPass*60, "statements/min")
}

func BenchmarkSchedulerPassIdle(b *testing.B) {
	benchmarkSchedulerPass(b, 0)
}

func BenchmarkSchedulerPassTenRunning(b *testing.B) {
	benchmarkSchedulerPass(b, 10)
}

// runtimeStoreWithoutSnapshots hides the SchedulerSnapshotStore capability so
// the benchmark measures the pre-change per-concern scheduler reads.
type runtimeStoreWithoutSnapshots struct {
	RuntimeStore
}

func BenchmarkSchedulerPassFallbackIdle(b *testing.B) {
	pool, tracer := benchPool(b)
	if testRuntimeStoreFactory == nil {
		b.Skip("runtime store factory not installed")
	}

	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	rt := New(pool, benchMarket{price: decimal.MustParse("100")}, logger,
		WithRuntimeStore(runtimeStoreWithoutSnapshots{testRuntimeStoreFactory(pool)}))
	rt.autoResumePending = false
	ctx := b.Context()
	rt.SchedulerPassForTest(ctx)

	statements := 0
	b.ReportAllocs()
	for index := 0; index < b.N; index++ {
		before := tracer.statements
		rt.SchedulerPassForTest(ctx)
		statements += tracer.statements - before
	}
	perPass := float64(statements) / float64(b.N)
	b.ReportMetric(perPass, "statements/op")
	b.ReportMetric(perPass*60, "statements/min")
}
