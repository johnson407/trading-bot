package runtime

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func liveDeferralRuntime(pool *pgxpool.Pool, client *parityClient, store *fakeLiveStore, now func() time.Time) *Runtime {
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	rt := &Runtime{
		db:                 pool,
		now:                now,
		logger:             logger,
		liveTrading:        true,
		firstScheduled:     map[int64]time.Time{},
		riskEventNotBefore: map[riskEventKey]time.Time{},
		autoResumeBots:     map[int64]struct{}{},
	}
	rt.liveClients = func(context.Context, *Bot) (exchange.Client, error) { return client, nil }
	rt.liveExecutor = newLiveExecutor(store, rt.liveClients, true, time.Minute, now, logger)

	return rt
}

func deferralSellBot(userID, botID int64, base string) *Bot {
	bot := sellCapBot(base)
	bot.ID = botID
	bot.UserID = userID

	return bot
}

func TestLivePlacementDefersDustCappedSellThrottlesSellDeferredActivity(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	userID, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.0002"}`)

	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.0001998")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rt := liveDeferralRuntime(pool, client, store, func() time.Time { return now })
	bot := deferralSellBot(userID, botID, "0.0001998")
	intents := []strategy.OrderIntent{
		{Side: strategy.SideSell, Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0002")},
		{Side: strategy.SideSell, Price: decimal.MustParse("11"), Quantity: decimal.MustParse("0.0002")},
	}

	placed, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, intents, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 || len(store.placed) != 0 {
		t.Fatalf("placed = %d client=%d store=%d, want no dust sells", placed, len(client.placed), len(store.placed))
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM risk_events WHERE bot_id=$1 AND type='risk.invalid_order'`, 0, botID)
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred' AND severity='warning'`, 1, botID)

	var deferred int
	if err := pool.QueryRow(ctx,
		`SELECT (context->>'orders_deferred')::int FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`,
		botID,
	).Scan(&deferred); err != nil {
		t.Fatalf("read orders_deferred: %v", err)
	}
	if deferred != 2 {
		t.Fatalf("orders_deferred = %d, want 2", deferred)
	}
	var reason int
	if err := pool.QueryRow(ctx,
		`SELECT (context->'reasons'->>'below_min_notional')::int FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`,
		botID,
	).Scan(&reason); err != nil {
		t.Fatalf("read below_min_notional reason: %v", err)
	}
	if reason != 2 {
		t.Fatalf("below_min_notional = %d, want 2", reason)
	}

	if _, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, intents, nil, sellCapLimits()); err != nil {
		t.Fatalf("place inside cooldown: %v", err)
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 1, botID)

	now = now.Add(5*time.Minute + time.Second)
	if _, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, intents, nil, sellCapLimits()); err != nil {
		t.Fatalf("place after cooldown: %v", err)
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 2, botID)
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM risk_events WHERE bot_id=$1 AND type='risk.invalid_order'`, 0, botID)
}

func TestLivePlacementZeroCappedSellStaysSilent(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	userID, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.0002"}`)

	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.00004")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rt := liveDeferralRuntime(pool, client, store, func() time.Time { return now })
	bot := deferralSellBot(userID, botID, "0.00004")

	placed, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 {
		t.Fatalf("placed = %d/%d, want no zero-capped sell", placed, len(client.placed))
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM risk_events WHERE bot_id=$1 AND type='risk.invalid_order'`, 0, botID)
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 0, botID)
}

func TestLivePlacementUncappedSellBelowMinimumRemainsInvalidOrder(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	userID, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.0001"}`)

	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("1")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rt := liveDeferralRuntime(pool, client, store, func() time.Time { return now })
	bot := deferralSellBot(userID, botID, "1")

	placed, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0001"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 {
		t.Fatalf("placed = %d/%d, want none below min notional", placed, len(client.placed))
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM risk_events WHERE bot_id=$1 AND type='risk.invalid_order' AND severity='critical'`, 1, botID)
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 0, botID)
}

func TestSellDeferralActivityWriteFailureReleasesCooldown(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	userID, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.0002"}`)

	if _, err := pool.Exec(ctx, `
		CREATE OR REPLACE FUNCTION test_block_sell_deferral_activity() RETURNS trigger AS $$
		BEGIN
			IF NEW.type = 'order.sell_deferred' THEN
				RAISE EXCEPTION 'injected sell deferral activity failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		CREATE TRIGGER test_block_sell_deferral_activity_trigger
			BEFORE INSERT ON activity_logs
			FOR EACH ROW EXECUTE FUNCTION test_block_sell_deferral_activity();
	`); err != nil {
		t.Fatalf("install activity failure trigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS test_block_sell_deferral_activity_trigger ON activity_logs`)
		_, _ = pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS test_block_sell_deferral_activity()`)
	})

	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.0001998")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	rt := liveDeferralRuntime(pool, client, store, func() time.Time { return now })
	bot := deferralSellBot(userID, botID, "0.0001998")
	intents := []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0002"),
	}}

	if _, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, intents, nil, sellCapLimits()); err != nil {
		t.Fatalf("failing place: %v", err)
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 0, botID)

	if _, err := pool.Exec(ctx, `DROP TRIGGER IF EXISTS test_block_sell_deferral_activity_trigger ON activity_logs`); err != nil {
		t.Fatalf("drop activity failure trigger: %v", err)
	}
	if _, err := rt.liveExecutor.place(ctx, rt, bot, &gridState{ID: 1}, intents, nil, sellCapLimits()); err != nil {
		t.Fatalf("retry place: %v", err)
	}
	assertCountQuery(t, ctx, pool, `SELECT COUNT(*) FROM activity_logs WHERE bot_id=$1 AND type='order.sell_deferred'`, 1, botID)
}
