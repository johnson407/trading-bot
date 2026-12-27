package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func insertLiveGridBot(t *testing.T, ctx context.Context, pool *pgxpool.Pool, configJSON string) (int64, int64) {
	t.Helper()

	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Live grid', $1, 'x', now(), now()) RETURNING id`,
		fmt.Sprintf("live-grid-%d@example.test", time.Now().UnixNano()),
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, base_inventory, quote_inventory, fee_rate, tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Live grid bot', 'binance', 'BTC/USDT', 'simple-grid', 'live', 'running', 'running',
		 '1000', '0.012', '1000', '0', 1, '{}'::jsonb, now(), now())
		 RETURNING id`, userID).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, state_version, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, 1, now(), now())`,
		botID, configJSON,
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	return userID, botID
}

func insertLiveGridParams(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID int64, center, spacingType, spacing string, levels []struct {
	sequence int
	price    string
	side     string
}) (int64, map[int]int64) {
	t.Helper()

	var gridID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 'active', now(), now()) RETURNING id`,
		botID, center, spacingType, len(levels), spacing,
	).Scan(&gridID); err != nil {
		t.Fatalf("insert grid: %v", err)
	}

	ids := map[int]int64{}
	for _, level := range levels {
		var levelID int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO grid_levels (grid_id, sequence, price, side, state, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 'idle', now(), now()) RETURNING id`,
			gridID, level.sequence, level.price, level.side,
		).Scan(&levelID); err != nil {
			t.Fatalf("insert grid level: %v", err)
		}
		ids[level.sequence] = levelID
	}

	return gridID, ids
}

func insertLiveGrid(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID int64, levels []struct {
	sequence int
	price    string
	side     string
}) (int64, map[int]int64) {
	t.Helper()

	return insertLiveGridParams(t, ctx, pool, botID, "49326.84", "geometric", "0.005", levels)
}

func insertFilledLiveOrder(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID, gridID, levelID int64, clientID, side, orderPrice, fillPrice, quantity string) (int64, int64) {
	t.Helper()

	var orderID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO orders (bot_id, grid_id, grid_level_id, client_order_id, exchange_order_id, mode, side, type,
		 price, quantity, filled_quantity, status, requested_at, opened_at, closed_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 'live', $6, 'limit', $7, $8, $8, 'filled', now(), now(), now(), now(), now())
		 RETURNING id`,
		botID, gridID, levelID, clientID, "ex-"+clientID, side, orderPrice, quantity,
	).Scan(&orderID); err != nil {
		t.Fatalf("insert order: %v", err)
	}

	var fillID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO fills (bot_id, order_id, exchange, exchange_fill_id, side, price, quantity, fee, fee_currency, filled_at, created_at, updated_at)
		 VALUES ($1, $2, 'binance', $3, $4, $5, $6, '0', 'USDT', now(), now(), now())
		 RETURNING id`,
		botID, orderID, clientID+"-fill", side, fillPrice, quantity,
	).Scan(&fillID); err != nil {
		t.Fatalf("insert fill: %v", err)
	}

	return orderID, fillID
}

func liveDisarmGridLevels(t *testing.T) []strategy.GridLevelPlan {
	t.Helper()

	levels, err := strategy.BuildLevels(
		"simple-grid",
		decimal.MustParse("49326.84"),
		strategy.SpacingGeometric,
		decimal.MustParse("0.005"),
		1,
	)
	if err != nil {
		t.Fatalf("build levels: %v", err)
	}

	return levels
}

func TestLiveFillUsesPlanLevelPriceForDisarmIdentity(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	levels := liveDisarmGridLevels(t)
	sell := levels[len(levels)-1]

	_, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"49326.84","levels_per_side":1,"spacing_type":"geometric","spacing_value":"0.005","order_quantity":"0.00025"}`)
	gridID, levelIDs := insertLiveGrid(t, ctx, pool, botID, []struct {
		sequence int
		price    string
		side     string
	}{{sequence: sell.Sequence, price: sell.Price.String(), side: string(sell.Side)}})
	roundedSell, ok := roundOrderValue(sell.Price, decimal.Zero(), 2)
	if !ok {
		t.Fatal("round sell price")
	}
	insertFilledLiveOrder(t, ctx, pool, botID, gridID, levelIDs[sell.Sequence], "sell-1", "sell",
		roundedSell.String(), roundedSell.String(), "0.00025")

	trading := New(pool, nil, nil)
	fills, err := trading.unappliedLiveFills(ctx, botID)
	if err != nil {
		t.Fatalf("unapplied live fills: %v", err)
	}
	if len(fills) != 1 {
		t.Fatalf("fills = %d, want 1", len(fills))
	}
	if !fills[0].OrderPrice.Equals(sell.Price) {
		t.Fatalf("fill level identity price = %s, want plan-level %s", fills[0].OrderPrice.String(), sell.Price.String())
	}
}

func TestLivePairedFillRearmsUsingPlanLevelPrice(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	levels := liveDisarmGridLevels(t)
	buy, sell := levels[0], levels[len(levels)-1]

	_, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"49326.84","levels_per_side":1,"spacing_type":"geometric","spacing_value":"0.005","order_quantity":"0.00025"}`)
	gridID, levelIDs := insertLiveGrid(t, ctx, pool, botID, []struct {
		sequence int
		price    string
		side     string
	}{
		{sequence: buy.Sequence, price: buy.Price.String(), side: string(buy.Side)},
		{sequence: sell.Sequence, price: sell.Price.String(), side: string(sell.Side)},
	})
	roundedBuy, ok := roundOrderValue(buy.Price, decimal.Zero(), 2)
	if !ok {
		t.Fatal("round buy price")
	}
	roundedSell, ok := roundOrderValue(sell.Price, decimal.Zero(), 2)
	if !ok {
		t.Fatal("round sell price")
	}
	_, sellFillID := insertFilledLiveOrder(t, ctx, pool, botID, gridID, levelIDs[sell.Sequence], "sell-2", "sell",
		roundedSell.String(), roundedSell.String(), "0.00025")

	trading := New(pool, nil, nil)
	impl := strategy.NewSimpleGrid()
	config := strategy.Config{Key: "simple-grid", Values: map[string]any{
		"center_price": "49326.84", "levels_per_side": 1, "spacing_type": "geometric",
		"spacing_value": "0.005", "order_quantity": "0.00025",
	}}
	state, applied, _, err := trading.applyLiveFills(ctx, &Bot{ID: botID, UserID: 1, Mode: "live", Symbol: "BTC/USDT", StrategyKey: "simple-grid"},
		impl, config, strategy.MarketSnapshot{}, strategy.NewState())
	if err != nil {
		t.Fatalf("apply sell fill: %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("applied = %d, want 1", len(applied))
	}

	disarmed := state.Get("disarmed_levels", nil)
	entries, ok := disarmed.(map[string]any)
	if !ok {
		t.Fatalf("disarmed_levels = %#v, want map", disarmed)
	}
	if _, present := entries[sell.Price.String()]; !present {
		t.Fatalf("disarmed levels = %#v, want plan-level sell key %s", entries, sell.Price.String())
	}
	if _, present := entries[roundedSell.String()]; present {
		t.Fatalf("disarmed levels contain rounded order price %s: %#v", roundedSell.String(), entries)
	}

	if _, err := pool.Exec(ctx, `UPDATE fills SET strategy_applied_at = now() WHERE id = $1`, sellFillID); err != nil {
		t.Fatalf("mark sell fill applied: %v", err)
	}
	insertFilledLiveOrder(t, ctx, pool, botID, gridID, levelIDs[buy.Sequence], "buy-1", "buy",
		roundedBuy.String(), roundedBuy.String(), "0.00025")

	rearmed, applied, _, err := trading.applyLiveFills(ctx, &Bot{ID: botID, UserID: 1, Mode: "live", Symbol: "BTC/USDT", StrategyKey: "simple-grid"},
		impl, config, strategy.MarketSnapshot{}, state)
	if err != nil {
		t.Fatalf("apply paired fill: %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("paired applied = %d, want 1", len(applied))
	}
	entries, _ = rearmed.Get("disarmed_levels", nil).(map[string]any)
	if _, present := entries[sell.Price.String()]; present {
		t.Fatalf("sell level %s was not re-armed: %#v", sell.Price.String(), entries)
	}
	if _, present := entries[buy.Price.String()]; !present {
		t.Fatalf("buy level %s was not disarmed: %#v", buy.Price.String(), entries)
	}
}
