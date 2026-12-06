package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func insertCrossedIntentBot(t *testing.T, ctx context.Context, pool *pgxpool.Pool, userID int64) int64 {
	t.Helper()

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		    capital_allocation, base_inventory, quote_inventory, fee_rate, tick_interval_seconds, settings,
		    created_at, updated_at)
		 VALUES ($1, $2, 'binance', 'BTC/USDT', 'simple-grid', 'paper', 'running', 'running',
		    '1000', '0', '1000', '0', 10, '{"mark_price":"100"}'::jsonb, now(), now())
		 RETURNING id`,
		userID, fmt.Sprintf("Crossed %d", time.Now().UnixNano()),
	).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM bots WHERE id = $1`, botID)
	})

	if _, err := pool.Exec(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, '100', 'arithmetic', 6, '1', 'active', now(), now())`,
		botID,
	); err != nil {
		t.Fatalf("insert grid: %v", err)
	}

	return botID
}

func TestPaperPlacementSkipsCrossedIntents(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertCrossedIntentBot(t, ctx, pool, userID)

	trading := New(pool, nil, nil)
	bot, err := trading.loadBot(ctx, botID)
	if err != nil {
		t.Fatalf("load bot: %v", err)
	}
	active, err := trading.activeGrid(ctx, botID)
	if err != nil {
		t.Fatalf("active grid: %v", err)
	}

	stats := newTickStats(botID, time.Now())
	stats.userID = userID
	ctx = withTickStats(ctx, stats)

	intents := []strategy.OrderIntent{
		{Side: strategy.SideBuy, Price: decimal.MustParse("101"), Quantity: decimal.MustParse("1")},
		{Side: strategy.SideSell, Price: decimal.MustParse("99"), Quantity: decimal.MustParse("1")},
		{Side: strategy.SideBuy, Price: decimal.MustParse("90"), Quantity: decimal.MustParse("1")},
	}

	placed, err := trading.placeOrders(ctx, bot, active, intents, nil, nil)
	if err != nil {
		t.Fatalf("placeOrders: %v", err)
	}
	if placed != 1 {
		t.Fatalf("placed = %d, want 1", placed)
	}
	if stats.crossedIntents != 2 {
		t.Fatalf("crossed intents = %d, want 2", stats.crossedIntents)
	}

	var prices []string
	rows, err := pool.Query(ctx, `SELECT price::text FROM orders WHERE bot_id = $1 ORDER BY price`, botID)
	if err != nil {
		t.Fatalf("read orders: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var price string
		if err := rows.Scan(&price); err != nil {
			t.Fatalf("scan order: %v", err)
		}
		prices = append(prices, price)
	}
	if len(prices) != 1 || prices[0] != "90.0000000000000000" {
		t.Fatalf("order prices = %v, want [90.0000000000000000]", prices)
	}

	trading.flushCrossedIntents(ctx, stats)

	var activityCount int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM activity_logs WHERE bot_id = $1 AND type = 'order.crossed_level'`, botID,
	).Scan(&activityCount); err != nil {
		t.Fatalf("count activity: %v", err)
	}
	if activityCount != 1 {
		t.Fatalf("order.crossed_level rows = %d, want 1 aggregated row", activityCount)
	}
}

func TestCrossedIntentIsRetriedAfterTheMarketMoves(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertCrossedIntentBot(t, ctx, pool, userID)

	trading := New(pool, nil, nil)
	bot, err := trading.loadBot(ctx, botID)
	if err != nil {
		t.Fatalf("load bot: %v", err)
	}
	active, err := trading.activeGrid(ctx, botID)
	if err != nil {
		t.Fatalf("active grid: %v", err)
	}

	stats := newTickStats(botID, time.Now())
	stats.userID = userID
	ctx = withTickStats(ctx, stats)
	intent := strategy.OrderIntent{Side: strategy.SideBuy, Price: decimal.MustParse("101"), Quantity: decimal.MustParse("1")}

	if placed, err := trading.placeOrders(ctx, bot, active, []strategy.OrderIntent{intent}, nil, nil); err != nil || placed != 0 {
		t.Fatalf("first placement = %d, %v; want 0, nil", placed, err)
	}
	if stats.crossedIntents != 1 {
		t.Fatalf("crossed intents = %d, want 1", stats.crossedIntents)
	}

	if _, err := pool.Exec(ctx, `UPDATE bots SET settings = '{"mark_price":"105"}'::jsonb WHERE id = $1`, botID); err != nil {
		t.Fatalf("move mark: %v", err)
	}
	bot, err = trading.loadBot(ctx, botID)
	if err != nil {
		t.Fatalf("reload bot: %v", err)
	}

	if placed, err := trading.placeOrders(ctx, bot, active, []strategy.OrderIntent{intent}, nil, nil); err != nil || placed != 1 {
		t.Fatalf("retry placement = %d, %v; want 1, nil", placed, err)
	}
}

func TestLiveVenueSkipsCrossedIntentAndRecordsActivity(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertCrossedIntentBot(t, ctx, pool, userID)

	if _, err := pool.Exec(ctx,
		`UPDATE bots SET mode = 'live', settings = '{"mark_price":"100"}'::jsonb WHERE id = $1`,
		botID,
	); err != nil {
		t.Fatalf("make bot live: %v", err)
	}

	fake := &liveStartFake{}
	trading := New(pool, nil, nil,
		WithLiveTrading(true),
		WithLiveClients(func(context.Context, *Bot) (exchange.Client, error) { return fake, nil }),
	)

	bot, err := trading.loadBot(ctx, botID)
	if err != nil {
		t.Fatalf("load bot: %v", err)
	}
	active, err := trading.activeGrid(ctx, botID)
	if err != nil {
		t.Fatalf("active grid: %v", err)
	}

	stats := newTickStats(botID, time.Now())
	stats.userID = userID
	ctx = withTickStats(ctx, stats)

	placed, err := trading.placeLiveOrders(ctx, bot, active, []strategy.OrderIntent{
		{Side: strategy.SideBuy, Price: decimal.MustParse("101"), Quantity: decimal.MustParse("1")},
		{Side: strategy.SideBuy, Price: decimal.MustParse("90"), Quantity: decimal.MustParse("1")},
	}, nil, nil)
	if err != nil {
		t.Fatalf("placeLiveOrders: %v", err)
	}
	if placed != 1 || fake.placeCalls != 1 {
		t.Fatalf("placed=%d venue calls=%d, want 1/1", placed, fake.placeCalls)
	}
	if stats.crossedIntents != 1 {
		t.Fatalf("crossed intents = %d, want 1", stats.crossedIntents)
	}

	trading.flushCrossedIntents(ctx, stats)

	var activity int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM activity_logs WHERE bot_id = $1 AND type = 'order.crossed_level'`, botID,
	).Scan(&activity); err != nil {
		t.Fatalf("count crossed activity: %v", err)
	}
	if activity != 1 {
		t.Fatalf("order.crossed_level activity rows = %d, want 1", activity)
	}
}

func TestLivePlacementSkipsCrossedIntentsBeforeTheVenue(t *testing.T) {
	ctx := withTickStats(context.Background(), &tickStats{botID: 1, userID: 1})
	trading := New(nil, nil, nil)
	trading.liveExecutor = &LiveExecutor{}

	bot := &Bot{
		ID: 1, UserID: 1, Mode: "live",
		Settings: map[string]any{"mark_price": "100"},
	}
	active := &gridState{ID: 1}

	placed, err := trading.placeLiveOrders(ctx, bot, active, []strategy.OrderIntent{
		{Side: strategy.SideBuy, Price: decimal.MustParse("101"), Quantity: decimal.MustParse("1")},
		{Side: strategy.SideSell, Price: decimal.MustParse("99"), Quantity: decimal.MustParse("1")},
	}, nil, nil)
	if err != nil {
		t.Fatalf("placeLiveOrders: %v", err)
	}
	if placed != 0 {
		t.Fatalf("placed = %d, want 0", placed)
	}

	stats, _ := ctx.Value(tickStatsKey{}).(*tickStats)
	if stats.crossedIntents != 2 {
		t.Fatalf("crossed intents = %d, want 2", stats.crossedIntents)
	}
}
