package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/protocol"
)

type offMarketTestMarket struct {
	price decimal.Decimal
}

func (m offMarketTestMarket) Last(context.Context, string, string) (decimal.Decimal, error) {
	return m.price, nil
}

type liveStartFake struct {
	placeCalls int
	lastPlace  exchange.PlaceRequest
}

func (f *liveStartFake) Exchange() string { return "binance" }

func (f *liveStartFake) PlaceLimit(_ context.Context, request exchange.PlaceRequest) (exchange.Order, error) {
	f.placeCalls++
	f.lastPlace = request

	return exchange.Order{
		ExchangeOrderID: "fake-exchange-order",
		ClientOrderID:   request.ClientOrderID,
		Status:          exchange.StatusOpen,
		Side:            request.Side,
		Price:           request.Price,
		Quantity:        request.Quantity,
		FilledQuantity:  decimal.Zero(),
		UpdatedAt:       time.Now().UTC(),
	}, nil
}

func (f *liveStartFake) Cancel(context.Context, string, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (f *liveStartFake) Order(context.Context, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (f *liveStartFake) OrderByClientID(context.Context, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (f *liveStartFake) OpenOrders(context.Context, string) ([]exchange.Order, error) {
	return nil, nil
}

func (f *liveStartFake) OrderTrades(context.Context, string, string) ([]exchange.Trade, error) {
	return nil, nil
}

func (f *liveStartFake) Rules(context.Context, string) (exchange.Rules, error) {
	return exchange.Rules{}, nil
}

func (f *liveStartFake) Balances(context.Context) ([]exchange.Balance, error) {
	return []exchange.Balance{{Asset: "BTC", Free: decimal.MustParse("2000")}}, nil
}

func insertOffMarketBot(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	userID int64,
	mode string,
	status string,
	center string,
	mark string,
	fresh bool,
	withGrid bool,
) int64 {
	t.Helper()

	settings := "{}"
	if mark != "" {
		markAt := time.Now().UTC()
		if !fresh {
			markAt = markAt.Add(-time.Hour)
		}
		settings = fmt.Sprintf(`{"mark_price":%q,"mark_price_at":%q}`, mark, markAt.Format(time.RFC3339Nano))
	}
	successAt := "now() - interval '1 hour'"
	if fresh {
		successAt = "now()"
	}

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		    capital_allocation, base_inventory, quote_inventory, fee_rate, tick_interval_seconds, settings,
		    last_successful_tick_at, created_at, updated_at)
		 VALUES ($1, $2, 'binance', 'BNB/BTC', 'simple-grid', $3, $4, 'running',
		    '1000', '0', '1000', '0', 10, $5::jsonb,
		    `+successAt+`, now(), now())
		 RETURNING id`,
		userID, fmt.Sprintf("Off-market %d", time.Now().UnixNano()), mode, status, settings,
	).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM bots WHERE id = $1`, botID)
	})

	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, now(), now())`,
		botID, fmt.Sprintf(`{"center_price":%q,"levels_per_side":6,"spacing_type":"arithmetic","spacing_value":"0.0001","order_quantity":"0.001"}`, center),
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	if withGrid {
		if _, err := pool.Exec(ctx,
			`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
			 VALUES ($1, $2, 'arithmetic', 12, '0.0001', 'active', now(), now())`,
			botID, center,
		); err != nil {
			t.Fatalf("insert grid: %v", err)
		}
	}

	return botID
}

func initializeOffMarketState(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID int64, center string) {
	t.Helper()

	if _, err := pool.Exec(ctx,
		`UPDATE strategy_configs
		    SET state = jsonb_build_object('version', 1, 'data', jsonb_build_object('center_price', $2::text)),
		        state_version = 1,
		        updated_at = now()
		  WHERE bot_id = $1`,
		botID, center,
	); err != nil {
		t.Fatalf("initialize strategy state: %v", err)
	}
}

func botStatusAndPauseReason(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID int64) (string, *string) {
	t.Helper()

	var status string
	var reason *string
	if err := pool.QueryRow(ctx, `SELECT status, pause_reason FROM bots WHERE id = $1`, botID).Scan(&status, &reason); err != nil {
		t.Fatalf("read bot %d: %v", botID, err)
	}

	return status, reason
}

func TestStartGuardPausesOffMarketInitializedLadder(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "50000", "0.009897", true, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	trading := New(pool, nil, nil)
	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}

	var events int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM risk_events WHERE bot_id = $1 AND type = 'risk.grid_off_market'`, botID,
	).Scan(&events); err != nil {
		t.Fatalf("count risk events: %v", err)
	}
	if events != 1 {
		t.Fatalf("risk.grid_off_market events = %d, want 1", events)
	}
}

func TestStartGuardStopsALiveBotBeforeAnyVenueOrder(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "live", "paused", "50000", "0.009897", true, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	fake := &liveStartFake{}
	trading := New(pool, nil, nil,
		WithLiveTrading(true),
		WithLiveClients(func(context.Context, *Bot) (exchange.Client, error) { return fake, nil }),
	)

	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}
	if fake.placeCalls != 0 {
		t.Fatalf("venue place calls = %d, want 0", fake.placeCalls)
	}
}

func TestStartGuardUsesTheActiveGridCenter(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "50000", "0.009897", true, false)

	if _, err := pool.Exec(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, '0.0099', 'arithmetic', 12, '0.0001', 'active', now(), now())`,
		botID,
	); err != nil {
		t.Fatalf("insert recentered grid: %v", err)
	}
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	trading := New(pool, nil, nil)
	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "running" || reason != nil {
		t.Fatalf("status=%q reason=%v, want running with no pause", status, reason)
	}
}

func TestStartGuardAllowsAnUninitializedResetRebuildToStart(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "0.0099", "0.009897", true, false)

	if _, err := pool.Exec(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, '50000', 'arithmetic', 12, '0.0001', 'active', now(), now())`,
		botID,
	); err != nil {
		t.Fatalf("insert stale grid: %v", err)
	}

	trading := New(pool, offMarketTestMarket{price: decimal.MustParse("0.009897")}, nil)
	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "running" || reason != nil {
		t.Fatalf("status=%q reason=%v, want running because the reset rebuild is guarded by the first tick", status, reason)
	}

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("TickBot: %v", err)
	}

	var center string
	if err := pool.QueryRow(ctx,
		`SELECT center_price::text FROM grids WHERE bot_id = $1 AND status = 'active' ORDER BY id DESC LIMIT 1`,
		botID,
	).Scan(&center); err != nil {
		t.Fatalf("read rebuilt grid center: %v", err)
	}
	if !decimal.MustParse(center).Equals(decimal.MustParse("0.0099")) {
		t.Fatalf("rebuilt grid center = %q, want 0.0099", center)
	}
}

func TestDesiredStatusStartIsGuarded(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "stopped", "50000", "0.009897", true, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	trading := New(pool, nil, nil)
	if err := trading.applyDesired(ctx, botID); err != nil {
		t.Fatalf("applyDesired: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}
}

func TestAutoResumeIsGuarded(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "50000", "0.009897", true, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	if _, err := pool.Exec(ctx,
		`UPDATE bots
		    SET pause_reason = $2, pause_reason_recorded_at = now(), updated_at = now()
		  WHERE id = $1`,
		botID, pauseCauseStaleTick.String(),
	); err != nil {
		t.Fatalf("set stale pause: %v", err)
	}

	trading := New(pool, nil, nil)
	if err := trading.autoResumeStalePausedBots(ctx); err != nil {
		t.Fatalf("auto-resume: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}

	var resumed int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM activity_logs WHERE bot_id = $1 AND type = 'bot.auto_resumed'`, botID,
	).Scan(&resumed); err != nil {
		t.Fatalf("count auto-resume activity: %v", err)
	}
	if resumed != 0 {
		t.Fatalf("auto-resume activity rows = %d, want 0", resumed)
	}
}

func TestStartGuardSkipsAStaleMark(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "50000", "0.009897", false, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	trading := New(pool, nil, nil)
	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "running" || reason != nil {
		t.Fatalf("status=%q reason=%v, want running because the stored mark is stale", status, reason)
	}
}

func TestStartGuardUsesTheMarkTimestampNotTheLastSuccessfulTick(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "paused", "50000", "0.009897", false, true)
	initializeOffMarketState(t, ctx, pool, botID, "50000")

	// A start refreshes last_successful_tick_at without refreshing the mark.
	if _, err := pool.Exec(ctx,
		`UPDATE bots SET last_successful_tick_at = now() WHERE id = $1`, botID,
	); err != nil {
		t.Fatalf("refresh last successful tick: %v", err)
	}

	trading := New(pool, nil, nil)
	if err := trading.applyStatus(ctx, protocol.Envelope{BotID: botID, UserID: userID}, "running", false); err != nil {
		t.Fatalf("applyStatus: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "running" || reason != nil {
		t.Fatalf("status=%q reason=%v, want running because the mark timestamp is stale", status, reason)
	}
}

func TestFirstLadderGuardPausesBeforePersistingAnything(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "running", "50000", "", false, false)

	trading := New(pool, offMarketTestMarket{price: decimal.MustParse("0.009897")}, nil)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("TickBot: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}

	var grids, orders int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM grids WHERE bot_id = $1`, botID).Scan(&grids); err != nil {
		t.Fatalf("count grids: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE bot_id = $1`, botID).Scan(&orders); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if grids != 0 || orders != 0 {
		t.Fatalf("grids=%d orders=%d, want none on the pause path", grids, orders)
	}

	var center, market, ratio string
	if err := pool.QueryRow(ctx,
		`SELECT context->>'center_price', context->>'market_price', context->>'ratio'
		 FROM risk_events WHERE bot_id = $1 AND type = 'risk.grid_off_market'`, botID,
	).Scan(&center, &market, &ratio); err != nil {
		t.Fatalf("read risk event context: %v", err)
	}
	if center != "50000" || market != "0.009897" || ratio == "" {
		t.Fatalf("risk context = center %q market %q ratio %q", center, market, ratio)
	}
}

func TestFirstLadderGuardPausesAResetRebuildBeforeReplacingTheGrid(t *testing.T) {
	pool := autoResumeTestPool(t)
	ctx := context.Background()
	userID := autoResumeTestUser(t, ctx, pool)
	botID := insertOffMarketBot(t, ctx, pool, userID, "paper", "running", "50000", "", false, true)

	trading := New(pool, offMarketTestMarket{price: decimal.MustParse("0.009897")}, nil)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("TickBot: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != pauseCauseGridOffMarket.String() {
		t.Fatalf("status=%q reason=%v, want paused/grid_off_market", status, reason)
	}

	var grids, orders int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM grids WHERE bot_id = $1`, botID).Scan(&grids); err != nil {
		t.Fatalf("count grids: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE bot_id = $1`, botID).Scan(&orders); err != nil {
		t.Fatalf("count orders: %v", err)
	}
	if grids != 1 || orders != 0 {
		t.Fatalf("grids=%d orders=%d, want the existing grid unchanged and no orders", grids, orders)
	}
}
