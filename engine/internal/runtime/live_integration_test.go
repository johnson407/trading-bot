package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/protocol"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
)

// fakeLive is a deterministic in-memory exchange used only by these
// integration tests. It is not a production adapter and never contacts a venue.
type fakeLive struct {
	mu                sync.Mutex
	orders            map[string]exchange.Order
	trades            map[string][]exchange.Trade
	open              []string
	placed            []exchange.PlaceRequest
	cancelled         []string
	reject            bool
	placeErr          error
	partialFill       string
	fillOnPlace       bool
	fillFully         bool
	cancelFill        bool
	openErr           error
	openCalls         int
	duplicate         bool
	lookupMiss        bool
	fee               *decimal.Decimal
	feeCurrency       string
	tradeErr          error
	tradeCalls        int
	baseFree          string
	balanceErr        error
	cancelPartialFill bool
}

func newFakeLive() *fakeLive {
	return &fakeLive{orders: map[string]exchange.Order{}, trades: map[string][]exchange.Trade{}}
}

func (f *fakeLive) appendTradeLocked(order exchange.Order, delta decimal.Decimal) {
	if !delta.IsPositive() {
		return
	}
	if f.trades == nil {
		f.trades = map[string][]exchange.Trade{}
	}
	key := order.ExchangeOrderID
	tradePrice := order.AveragePrice
	if !tradePrice.IsPositive() {
		tradePrice = order.Price
	}
	trade := exchange.Trade{
		TradeID:     fmt.Sprintf("%d", len(f.trades[key])+1),
		OrderID:     order.ExchangeOrderID,
		Side:        order.Side,
		Price:       tradePrice,
		Quantity:    delta,
		Fee:         f.fee,
		FeeCurrency: f.feeCurrency,
	}
	f.trades[key] = append(f.trades[key], trade)
}

func (f *fakeLive) Exchange() string { return "binance" }

func (f *fakeLive) PlaceLimit(_ context.Context, request exchange.PlaceRequest) (exchange.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.reject {
		return exchange.Order{}, &exchange.Error{Type: exchange.ErrorRejected, Exchange: "binance", Operation: "placeOrder", Message: "rejected by fake"}
	}
	if f.placeErr != nil {
		return exchange.Order{}, f.placeErr
	}
	if f.duplicate {
		return exchange.Order{}, &exchange.Error{Type: exchange.ErrorRejected, Exchange: "binance", Operation: "placeOrder", Message: "Duplicate order sent."}
	}

	order := exchange.Order{
		ExchangeOrderID: "ex-" + request.ClientOrderID,
		ClientOrderID:   request.ClientOrderID,
		Status:          exchange.StatusOpen,
		Side:            request.Side,
		Price:           request.Price,
		Quantity:        request.Quantity,
		FilledQuantity:  decimal.Zero(),
		AveragePrice:    request.Price,
		Fee:             f.fee,
		FeeCurrency:     f.feeCurrency,
	}
	if f.fillOnPlace {
		order.Status = exchange.StatusFilled
		order.FilledQuantity = request.Quantity
		f.appendTradeLocked(order, request.Quantity)
	}
	f.orders[request.ClientOrderID] = order
	f.open = append(f.open, request.ClientOrderID)
	f.placed = append(f.placed, request)

	return order, nil
}

func (f *fakeLive) Cancel(_ context.Context, _, exchangeOrderID, clientOrderID string) (exchange.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	key := clientOrderID
	if key == "" {
		key = exchangeOrderID
	}
	order, ok := f.orders[key]
	if !ok {
		return exchange.Order{}, &exchange.Error{Type: exchange.ErrorNotFound, Exchange: "binance", Operation: "cancelOrder", Message: "not found"}
	}
	if f.cancelPartialFill {
		previousFilled := order.FilledQuantity
		order.Status = exchange.StatusCanceled
		if half, err := order.Quantity.Div(decimal.FromInt(2)); err == nil {
			order.FilledQuantity = half
			f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
		}
	} else if f.cancelFill {
		previousFilled := order.FilledQuantity
		order.Status = exchange.StatusFilled
		order.FilledQuantity = order.Quantity
		f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
	} else {
		order.Status = exchange.StatusCanceled
	}
	f.orders[key] = order
	f.cancelled = append(f.cancelled, key)

	return order, nil
}

func (f *fakeLive) Order(_ context.Context, _, exchangeOrderID string) (exchange.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, order := range f.orders {
		if order.ExchangeOrderID == exchangeOrderID {
			return order, nil
		}
	}

	return exchange.Order{}, &exchange.Error{Type: exchange.ErrorNotFound, Exchange: "binance", Operation: "fetchOrder", Message: "not found"}
}

func (f *fakeLive) OrderByClientID(_ context.Context, _, clientOrderID string) (exchange.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.lookupMiss {
		f.lookupMiss = false

		return exchange.Order{}, &exchange.Error{Type: exchange.ErrorNotFound, Exchange: "binance", Operation: "fetchOrder", Message: "not found"}
	}

	order, ok := f.orders[clientOrderID]
	if !ok {
		return exchange.Order{}, &exchange.Error{Type: exchange.ErrorNotFound, Exchange: "binance", Operation: "fetchOrder", Message: "not found"}
	}
	if f.partialFill == clientOrderID && order.Status == exchange.StatusOpen {
		previousFilled := order.FilledQuantity
		order.Status = exchange.StatusPartiallyFilled
		if half, err := order.Quantity.Div(decimal.FromInt(2)); err == nil {
			order.FilledQuantity = half
			f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
		}
		f.orders[clientOrderID] = order
	}
	if f.fillFully && (order.Status == exchange.StatusOpen || order.Status == exchange.StatusPartiallyFilled) {
		previousFilled := order.FilledQuantity
		order.Status = exchange.StatusFilled
		order.FilledQuantity = order.Quantity
		f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
		f.orders[clientOrderID] = order
	}

	return order, nil
}

func (f *fakeLive) OpenOrders(context.Context, string) ([]exchange.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.openCalls++
	if f.openErr != nil {
		return nil, f.openErr
	}

	result := make([]exchange.Order, 0, len(f.open))
	for _, clientID := range f.open {
		order, ok := f.orders[clientID]
		if !ok {
			continue
		}
		if f.partialFill == clientID && order.Status == exchange.StatusOpen {
			previousFilled := order.FilledQuantity
			order.Status = exchange.StatusPartiallyFilled
			if half, err := order.Quantity.Div(decimal.FromInt(2)); err == nil {
				order.FilledQuantity = half
				f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
			}
			f.orders[clientID] = order
		}
		if f.fillFully && (order.Status == exchange.StatusOpen || order.Status == exchange.StatusPartiallyFilled) {
			previousFilled := order.FilledQuantity
			order.Status = exchange.StatusFilled
			order.FilledQuantity = order.Quantity
			f.appendTradeLocked(order, order.FilledQuantity.Sub(previousFilled))
			f.orders[clientID] = order
		}
		if order.Status == exchange.StatusOpen || order.Status == exchange.StatusPartiallyFilled {
			result = append(result, order)
		}
	}

	return result, nil
}

func (f *fakeLive) OrderTrades(_ context.Context, _ string, exchangeOrderID string) ([]exchange.Trade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.tradeCalls++
	if f.tradeErr != nil {
		return nil, f.tradeErr
	}
	trades := f.trades[exchangeOrderID]
	result := make([]exchange.Trade, len(trades))
	copy(result, trades)

	return result, nil
}

func (f *fakeLive) Rules(context.Context, string) (exchange.Rules, error) {
	return exchange.Rules{
		Symbol:          "BTC/USDT",
		MinAmount:       decimal.MustParse("0.0001"),
		MinNotional:     decimal.MustParse("1"),
		PricePrecision:  2,
		AmountPrecision: 4,
	}, nil
}

func (f *fakeLive) Balances(context.Context) ([]exchange.Balance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.balanceErr != nil {
		return nil, f.balanceErr
	}
	baseFree := decimal.MustParse("1000")
	if f.baseFree != "" {
		baseFree = decimal.MustParse(f.baseFree)
	}

	return []exchange.Balance{
		{Asset: "USDT", Free: decimal.MustParse("1000"), Total: decimal.MustParse("1000")},
		{Asset: "BTC", Free: baseFree, Total: baseFree},
	}, nil
}

func liveTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("set RUNTIME_TEST_DSN to run the PostgreSQL runtime test")
	}

	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func seedLiveBot(t *testing.T, pool *pgxpool.Pool, quantity string) (int64, int64) {
	t.Helper()

	ctx := context.Background()
	var userID, botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Live integration', $1, 'x', now(), now()) RETURNING id`,
		fmt.Sprintf("live-%d@example.test", time.Now().UnixNano()),
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, quote_inventory, base_inventory, fee_rate, tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Live bot', 'binance', 'BTC/USDT', 'simple-grid', 'live', 'idle', 'running',
		 '1000', '1000', '0', '0', 1, '{}'::jsonb, now(), now())
		 RETURNING id`, userID).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, state_version, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, 1, now(), now())`,
		botID,
		fmt.Sprintf(`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":%q}`, quantity),
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	return userID, botID
}

func liveRuntime(pool *pgxpool.Pool, fake *fakeLive, enabled bool) *runtime.Runtime {
	return runtime.New(pool, &fixedMarket{price: "100"}, nil,
		runtime.WithLiveTrading(enabled),
		runtime.WithLiveClients(func(context.Context, *runtime.Bot) (exchange.Client, error) {
			return fake, nil
		}),
	)
}

func startBot(t *testing.T, ctx context.Context, trading *runtime.Runtime, userID, botID int64) {
	t.Helper()
	if err := trading.Process(ctx, command(protocol.CommandBotStart, userID, botID, nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
}

func latestOrder(t *testing.T, pool *pgxpool.Pool, botID int64) (int64, string, string, string) {
	t.Helper()
	var orderID int64
	var clientID, exchangeID, status string
	if err := pool.QueryRow(context.Background(),
		`SELECT id, client_order_id, COALESCE(exchange_order_id, ''), status FROM orders WHERE bot_id=$1 ORDER BY id DESC LIMIT 1`, botID,
	).Scan(&orderID, &clientID, &exchangeID, &status); err != nil {
		t.Fatalf("read live order: %v", err)
	}

	return orderID, clientID, exchangeID, status
}

func TestLivePlacementRoundsAndCancelAppliesPartialFill(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.123456")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if len(fake.placed) != 1 {
		t.Fatalf("placed = %d, want 1 (the sell side is unfunded)", len(fake.placed))
	}
	if got := fake.placed[0].Quantity.String(); got != "0.1234" {
		t.Errorf("placed quantity = %s, want venue-rounded 0.1234", got)
	}

	orderID, clientID, exchangeID, status := latestOrder(t, pool, botID)
	if exchangeID == "" || status != "open" {
		t.Fatalf("order = %s/%s, want an open order with an exchange id", exchangeID, status)
	}
	var openedAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT opened_at FROM orders WHERE id=$1`, orderID).Scan(&openedAt); err != nil {
		t.Fatalf("read opened_at: %v", err)
	}
	if openedAt == nil {
		t.Error("opened_at is null for a live placement")
	}

	// A partial fill is discovered by reconcile and applied to inventory. The
	// commission is paid in BNB, so it must not reduce the quote inventory.
	fee := decimal.MustParse("0.01")
	fake.mu.Lock()
	fake.partialFill = clientID
	fake.fee = &fee
	fake.feeCurrency = "BNB"
	fake.mu.Unlock()

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	var filled, base string
	if err := pool.QueryRow(ctx,
		`SELECT filled_quantity::text, (SELECT base_inventory::text FROM bots WHERE id=$1) FROM orders WHERE bot_id=$1 ORDER BY id DESC LIMIT 1`, botID,
	).Scan(&filled, &base); err != nil {
		t.Fatalf("read partial fill: %v", err)
	}
	if filled != "0.0617000000000000" || base != "0.0617000000000000" {
		t.Fatalf("filled/base = %s/%s, want 0.0617/0.0617", filled, base)
	}
	var quote string
	if err := pool.QueryRow(ctx, `SELECT quote_inventory::text FROM bots WHERE id=$1`, botID).Scan(&quote); err != nil {
		t.Fatalf("read quote inventory: %v", err)
	}
	if quote != "994.4470000000000000" {
		t.Errorf("quote inventory = %s, want the buy notional only (a BNB fee must not reduce quote)", quote)
	}

	// The cancel response reports the rest of the order filled. That delta must
	// reach inventory, but the cancellation is not confirmed: the command must
	// fail so it can be retried and the level must not be operator-disarmed.
	fake.mu.Lock()
	fake.cancelFill = true
	fake.mu.Unlock()

	payload, _ := json.Marshal(map[string]any{"order_id": orderID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err == nil {
		t.Fatal("cancel: expected an unconfirmed-cancel error")
	}
	if len(fake.cancelled) != 1 {
		t.Errorf("cancelled = %v, want one exchange cancel", fake.cancelled)
	}
	var operatorCanceledAt *time.Time
	if err := pool.QueryRow(ctx,
		`SELECT gl.operator_canceled_at FROM orders o JOIN grid_levels gl ON gl.id = o.grid_level_id WHERE o.id = $1`,
		orderID,
	).Scan(&operatorCanceledAt); err != nil {
		t.Fatalf("read operator marker: %v", err)
	}
	if operatorCanceledAt != nil {
		t.Error("operator_canceled_at was set for an unconfirmed cancel")
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1`, orderID).Scan(&status); err != nil {
		t.Fatalf("read canceled order: %v", err)
	}
	if status != "filled" {
		t.Errorf("status = %s, want filled to match the cancel response", status)
	}
	if err := pool.QueryRow(ctx, `SELECT base_inventory::text FROM bots WHERE id=$1`, botID).Scan(&base); err != nil {
		t.Fatalf("read base inventory: %v", err)
	}
	if base != "0.1234000000000000" {
		t.Errorf("base inventory = %s, want the fill that raced the cancel (0.1234)", base)
	}
}

func TestLiveFillDisarmsLevelAndIsMarkedApplied(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.2")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}

	fake.mu.Lock()
	fake.fillFully = true
	fake.mu.Unlock()
	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	// The next tick must feed the reconciled fill through the strategy's
	// OnFill, disarm the filled level, and mark the fill as applied.
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("fill tick: %v", err)
	}

	var applied *time.Time
	if err := pool.QueryRow(ctx,
		`SELECT strategy_applied_at FROM fills WHERE bot_id=$1 AND exchange <> 'paper' ORDER BY id DESC LIMIT 1`, botID,
	).Scan(&applied); err != nil {
		t.Fatalf("read applied fill: %v", err)
	}
	if applied == nil {
		t.Error("strategy_applied_at is null after the tick")
	}

	var side, status string
	if err := pool.QueryRow(ctx,
		`SELECT o.side, o.status FROM orders o WHERE o.bot_id=$1 ORDER BY o.id DESC LIMIT 1`, botID,
	).Scan(&side, &status); err != nil {
		t.Fatalf("read adjacent order: %v", err)
	}
	if side != "sell" || status != "open" {
		t.Errorf("adjacent order = %s/%s, want an open sell", side, status)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 2, botID)

	// A second tick must not re-buy the disarmed level.
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("second tick: %v", err)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 2, botID)
}

func TestLiveRejectionAndNewGeneration(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	firstID, firstClientID, _, _ := latestOrder(t, pool, botID)
	if firstID == 0 {
		t.Fatal("expected a first live order")
	}

	payload, _ := json.Marshal(map[string]any{"order_id": firstID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	// An operator cancel disarms the level: the next tick must not replace it.
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("post-cancel tick: %v", err)
	}
	stillID, stillClientID, _, stillStatus := latestOrder(t, pool, botID)
	if stillID != firstID || stillClientID != firstClientID || stillStatus != "canceled" {
		t.Fatalf("post-cancel order = %d/%s/%s, want the original canceled order", stillID, stillClientID, stillStatus)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 1, botID)

	var gridID int64
	var sequence int
	if err := pool.QueryRow(ctx,
		`SELECT o.grid_id, gl.sequence FROM orders o JOIN grid_levels gl ON gl.id = o.grid_level_id WHERE o.id = $1`,
		firstID,
	).Scan(&gridID, &sequence); err != nil {
		t.Fatalf("read canceled level: %v", err)
	}

	// A deliberate re-arm (a reset/reconcile equivalent) clears the marker. A
	// terminal order must still not have its client order ID reused.
	if _, err := pool.Exec(ctx,
		`UPDATE grid_levels SET operator_canceled_at = NULL WHERE grid_id = $1 AND sequence = $2`,
		gridID, sequence,
	); err != nil {
		t.Fatalf("re-arm level: %v", err)
	}
	fake.mu.Lock()
	fake.reject = true
	fake.mu.Unlock()

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("reject tick: %v", err)
	}
	secondID, secondClientID, _, secondStatus := latestOrder(t, pool, botID)
	if secondID == firstID {
		t.Fatal("rejecting a placement must create a new order row")
	}
	if secondClientID == firstClientID {
		t.Errorf("client ID %q was reused after a completed intent", secondClientID)
	}
	if secondStatus != "rejected" {
		t.Errorf("rejected status = %s, want rejected", secondStatus)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, botID)

	// Clearing the rejection re-arms with yet another generation.
	fake.mu.Lock()
	fake.reject = false
	fake.mu.Unlock()

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("re-arm tick: %v", err)
	}
	_, thirdClientID, thirdExchangeID, thirdStatus := latestOrder(t, pool, botID)
	if thirdClientID == firstClientID || thirdClientID == secondClientID {
		t.Errorf("client ID %q was reused after a terminal order", thirdClientID)
	}
	if thirdExchangeID == "" || thirdStatus != "open" {
		t.Errorf("re-armed order = %s/%s, want an open order with an exchange id", thirdExchangeID, thirdStatus)
	}
}

func TestLiveCancelWorksWithGateClosed(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, _, _, _ := latestOrder(t, pool, botID)

	closed := liveRuntime(pool, fake, false)
	payload, _ := json.Marshal(map[string]any{"order_id": orderID})
	if err := closed.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err != nil {
		t.Fatalf("cancel with gate closed: %v", err)
	}

	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, orderID).Scan(&status); err != nil {
		t.Fatalf("read canceled order: %v", err)
	}
	if status != "canceled" {
		t.Fatalf("status = %s, want canceled", status)
	}
	var marker *time.Time
	if err := pool.QueryRow(ctx,
		`SELECT gl.operator_canceled_at FROM orders o JOIN grid_levels gl ON gl.id = o.grid_level_id WHERE o.id = $1`,
		orderID,
	).Scan(&marker); err != nil {
		t.Fatalf("read operator marker: %v", err)
	}
	if marker == nil {
		t.Fatal("operator marker was not set with the gate closed")
	}

	if err := closed.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick with gate closed: %v", err)
	}
	if len(fake.placed) != 1 {
		t.Fatalf("placed = %d, want no placement with the gate closed", len(fake.placed))
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, botID)
}

func TestLivePendingIntentRetryReusesClientID(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, clientID, _, _ := latestOrder(t, pool, botID)

	// Simulate a crash after persisting the intent but before recording the
	// exchange response.
	if _, err := pool.Exec(ctx, `UPDATE orders SET exchange_order_id = NULL, status = 'pending' WHERE id=$1`, orderID); err != nil {
		t.Fatalf("simulate persist-before-place: %v", err)
	}
	fake.mu.Lock()
	delete(fake.orders, clientID)
	fake.open = nil
	fake.mu.Unlock()

	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 1, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("retry tick: %v", err)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 1, botID)

	_, retriedClientID, retriedExchangeID, retriedStatus := latestOrder(t, pool, botID)
	if retriedClientID != clientID || retriedExchangeID == "" || retriedStatus != "open" {
		t.Errorf("retry = %s/%s/%s, want the same client ID with an exchange id and open status", retriedClientID, retriedExchangeID, retriedStatus)
	}
}

func TestLiveDuplicateAcknowledgementAdoptsExistingOrder(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, clientID, exchangeID, _ := latestOrder(t, pool, botID)
	if exchangeID == "" {
		t.Fatal("expected a live exchange order")
	}

	// Simulate a lost place response: the exchange has the order, but the local
	// row is pending and the first lookup misses.
	if _, err := pool.Exec(ctx, `UPDATE orders SET exchange_order_id = NULL, status = 'pending' WHERE id=$1`, orderID); err != nil {
		t.Fatalf("simulate unknown outcome: %v", err)
	}
	fake.mu.Lock()
	fake.duplicate = true
	fake.lookupMiss = true
	fake.mu.Unlock()

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("duplicate tick: %v", err)
	}

	_, gotClientID, gotExchangeID, gotStatus := latestOrder(t, pool, botID)
	if gotClientID != clientID || gotExchangeID != exchangeID || gotStatus != "open" {
		t.Errorf("adopted order = %s/%s/%s, want %s/%s/open", gotClientID, gotExchangeID, gotStatus, clientID, exchangeID)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 1, botID)
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1 AND status='rejected'`, 0, botID)
}

func TestLiveRateLimitBlocksReconcileUntilRetryAfter(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}

	fake.mu.Lock()
	fake.openErr = &exchange.Error{
		Type:       exchange.ErrorRateLimit,
		Exchange:   "binance",
		Operation:  "openOrders",
		Message:    "too many requests",
		RetryAfter: time.Hour,
	}
	fake.mu.Unlock()

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("rate-limited reconcile: %v", err)
	}
	fake.mu.Lock()
	firstCalls := fake.openCalls
	fake.mu.Unlock()
	if firstCalls == 0 {
		t.Fatal("expected the first reconcile to contact the exchange")
	}

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("blocked reconcile: %v", err)
	}
	fake.mu.Lock()
	secondCalls := fake.openCalls
	fake.mu.Unlock()
	if secondCalls != firstCalls {
		t.Errorf("open-order calls = %d after Retry-After, want %d", secondCalls, firstCalls)
	}
}

func TestLiveStartRefusedWhenGateClosed(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, false)

	startBot(t, ctx, trading, userID, botID)
	assertBotState(t, pool, botID, "paused", "running")
	if len(fake.placed) != 0 {
		t.Errorf("placed = %d, want no placement while the gate is closed", len(fake.placed))
	}
}

func TestLiveAdmissionReservesFeeOnRestingBuy(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	if _, err := pool.Exec(ctx,
		`UPDATE strategy_configs SET configuration = '{"center_price":"100","levels_per_side":2,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"1"}'::json WHERE bot_id = $1`,
		botID,
	); err != nil {
		t.Fatalf("widen grid: %v", err)
	}

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("initial tick: %v", err)
	}

	// Leave the 80.00 resting buy open and remove the 90.00 one so the next
	// tick has a new 90.00 candidate. Its 90.09 fee plus the resting 80.08
	// needs 170.17 quote.
	if _, err := pool.Exec(ctx,
		`UPDATE orders SET status = 'canceled' WHERE bot_id = $1 AND side = 'buy' AND price = '90' AND status = 'open'`,
		botID,
	); err != nil {
		t.Fatalf("cancel 90 buy: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE bots SET quote_inventory = '170.16', fee_rate = '0.001' WHERE id = $1`, botID,
	); err != nil {
		t.Fatalf("set tight quote: %v", err)
	}

	buysBefore := countLiveBuys(fake)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tight tick: %v", err)
	}
	if got := countLiveBuys(fake) - buysBefore; got != 0 {
		t.Fatalf("buys = %d, want none when the resting fee does not fit", got)
	}

	if _, err := pool.Exec(ctx,
		`UPDATE bots SET quote_inventory = '170.17' WHERE id = $1`, botID,
	); err != nil {
		t.Fatalf("raise quote: %v", err)
	}
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("funded tick: %v", err)
	}

	var buys []exchange.PlaceRequest
	for _, placed := range fake.placed {
		if placed.Side == exchange.SideBuy && placed.Price.String() == "90" {
			buys = append(buys, placed)
		}
	}
	if len(buys) < 2 {
		t.Fatalf("90 buys = %d, want the initial and the funded placement", len(buys))
	}
}

func countLiveBuys(fake *fakeLive) int {
	total := 0
	for _, placed := range fake.placed {
		if placed.Side == exchange.SideBuy {
			total++
		}
	}

	return total
}

func botStatusAndPauseReason(t *testing.T, ctx context.Context, pool *pgxpool.Pool, botID int64) (string, *string) {
	t.Helper()
	var status string
	var reason *string
	if err := pool.QueryRow(ctx, `SELECT status, pause_reason FROM bots WHERE id = $1`, botID).Scan(&status, &reason); err != nil {
		t.Fatalf("read bot status: %v", err)
	}

	return status, reason
}

func botInventory(t *testing.T, pool *pgxpool.Pool, botID int64) (decimal.Decimal, decimal.Decimal, decimal.Decimal, decimal.Decimal) {
	t.Helper()
	var base, quote, realized, fees string
	if err := pool.QueryRow(context.Background(),
		`SELECT base_inventory::text, quote_inventory::text, realized_pnl::text, fees_paid::text FROM bots WHERE id=$1`, botID,
	).Scan(&base, &quote, &realized, &fees); err != nil {
		t.Fatalf("read inventory: %v", err)
	}

	return decimal.MustParse(base), decimal.MustParse(quote), decimal.MustParse(realized), decimal.MustParse(fees)
}

func TestLiveTradeFillPersistsBaseFeeAndIsIdempotentAcrossRestart(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.2")
	fake := newFakeLive()
	fee := decimal.MustParse("0.0002")
	fake.fee = &fee
	fake.feeCurrency = "BTC"
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, clientID, _, _ := latestOrder(t, pool, botID)

	fake.mu.Lock()
	fake.partialFill = clientID
	fake.mu.Unlock()
	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("partial reconcile: %v", err)
	}

	base, quote, realized, fees := botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.0998")) || !quote.Equals(decimal.MustParse("991")) {
		t.Fatalf("partial inventory base=%s quote=%s, want 0.0998/991", base, quote)
	}
	if !realized.Equals(decimal.MustParse("-0.018")) || !fees.Equals(decimal.MustParse("0.018")) {
		t.Fatalf("partial realized=%s fees=%s, want -0.018/0.018", realized, fees)
	}

	var exchangeFillID, feeCurrency, storedFee string
	if err := pool.QueryRow(ctx,
		`SELECT exchange_fill_id, fee_currency, fee::text FROM fills WHERE bot_id=$1 AND exchange <> 'paper' ORDER BY id LIMIT 1`, botID,
	).Scan(&exchangeFillID, &feeCurrency, &storedFee); err != nil {
		t.Fatalf("read fill: %v", err)
	}
	if exchangeFillID != clientID+"-trade-1" || feeCurrency != "BTC" || !decimal.MustParse(storedFee).Equals(fee) {
		t.Fatalf("fill id/currency/fee = %q/%q/%s", exchangeFillID, feeCurrency, storedFee)
	}

	// Simulate a restart that forgot the local filled quantity but still has
	// the persisted trade fill. Replaying the same venue trade must not apply
	// inventory twice.
	if _, err := pool.Exec(ctx, `UPDATE orders SET filled_quantity='0', status='partially_filled' WHERE id=$1`, orderID); err != nil {
		t.Fatalf("rewind order: %v", err)
	}
	restarted := liveRuntime(pool, fake, true)
	if err := restarted.Reconcile(ctx); err != nil {
		t.Fatalf("replayed reconcile: %v", err)
	}
	base, quote, realized, fees = botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.0998")) || !quote.Equals(decimal.MustParse("991")) ||
		!realized.Equals(decimal.MustParse("-0.018")) || !fees.Equals(decimal.MustParse("0.018")) {
		t.Fatalf("replayed inventory changed: base=%s quote=%s realized=%s fees=%s", base, quote, realized, fees)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)

	fake.mu.Lock()
	fake.fillFully = true
	fake.mu.Unlock()
	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("final reconcile: %v", err)
	}
	base, quote, realized, fees = botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.1996")) || !quote.Equals(decimal.MustParse("982")) {
		t.Fatalf("final inventory base=%s quote=%s, want 0.1996/982", base, quote)
	}
	if !realized.Equals(decimal.MustParse("-0.036")) || !fees.Equals(decimal.MustParse("0.036")) {
		t.Fatalf("final realized=%s fees=%s, want -0.036/0.036", realized, fees)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 2, botID)
}

func TestLiveLegacySyntheticFillConflictPausesBot(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, clientID, _, _ := latestOrder(t, pool, botID)

	if _, err := pool.Exec(ctx,
		`INSERT INTO fills (bot_id, order_id, exchange, exchange_fill_id, side, price, quantity, fee, fee_currency, filled_at, created_at, updated_at)
		 VALUES ($1, $2, 'binance', $3, 'buy', '90', '0.1', '0', 'USDT', now(), now(), now())`,
		botID, orderID, clientID+"-0.1",
	); err != nil {
		t.Fatalf("insert legacy fill: %v", err)
	}
	fake.mu.Lock()
	fake.partialFill = clientID
	fake.mu.Unlock()

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	status, reason := botStatusAndPauseReason(t, ctx, pool, botID)
	if status != "paused" || reason == nil || *reason != "reconciliation_conflict" {
		t.Fatalf("status=%q reason=%v, want paused/reconciliation_conflict", status, reason)
	}
	base, quote, _, _ := botInventory(t, pool, botID)
	if !base.IsZero() || !quote.Equals(decimal.MustParse("1000")) {
		t.Fatalf("legacy conflict changed inventory: base=%s quote=%s", base, quote)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)
}

func TestLivePlacementResponseFillFetchesVenueTrades(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	fake.fillOnPlace = true
	fee := decimal.MustParse("0.0001")
	fake.fee = &fee
	fake.feeCurrency = "BTC"
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	base, quote, _, _ := botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.0999")) || !quote.Equals(decimal.MustParse("991")) {
		t.Fatalf("placement fill inventory base=%s quote=%s, want 0.0999/991", base, quote)
	}
	fake.mu.Lock()
	tradeCalls := fake.tradeCalls
	fake.mu.Unlock()
	if tradeCalls == 0 {
		t.Fatal("placement response fill did not fetch venue trades")
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)
}

func TestLivePlacementResponseFillDefersTradeLookupWithoutFailingTick(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	fake.fillOnPlace = true
	fake.tradeErr = &exchange.Error{
		Type: exchange.ErrorConnection, Exchange: "binance", Operation: "myTrades", Message: "offline",
	}
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick with deferred placement fill: %v", err)
	}
	base, quote, _, _ := botInventory(t, pool, botID)
	if !base.IsZero() || !quote.Equals(decimal.MustParse("1000")) {
		t.Fatalf("deferred placement fill changed inventory: base=%s quote=%s", base, quote)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 0, botID)

	fake.mu.Lock()
	fake.tradeErr = nil
	fake.mu.Unlock()
	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile placement fill: %v", err)
	}
	base, quote, _, _ = botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.1")) || !quote.Equals(decimal.MustParse("991")) {
		t.Fatalf("reconciled placement fill inventory base=%s quote=%s, want 0.1/991", base, quote)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)
}

func TestLiveSellInsufficientBalanceRejectionPausesSafely(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	if _, err := pool.Exec(ctx,
		`UPDATE bots SET base_inventory = '0.1', average_entry_price = '90' WHERE id = $1`, botID,
	); err != nil {
		t.Fatalf("fund base inventory: %v", err)
	}
	fake := newFakeLive()
	fake.placeErr = &exchange.Error{
		Type: exchange.ErrorInsufficientFunds, Exchange: "binance", Operation: "placeOrder",
		Message: "Account has insufficient balance for requested action.",
	}
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}

	var status, pauseReason string
	if err := pool.QueryRow(ctx, `SELECT status, COALESCE(pause_reason, '') FROM bots WHERE id=$1`, botID).Scan(&status, &pauseReason); err != nil {
		t.Fatalf("read bot state: %v", err)
	}
	if status != "paused" || pauseReason != "tick_failure" {
		t.Fatalf("bot = %s/%s, want paused/tick_failure", status, pauseReason)
	}
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1 AND status='rejected'`, 1, botID)
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, botID)
	assertCount(t, pool, `SELECT count(*) FROM orders WHERE bot_id=$1`, 1, botID)
	assertCount(t, pool, `SELECT count(*) FROM risk_events WHERE bot_id=$1 AND type='risk.live_order_rejected' AND severity='critical'`, 1, botID)
	assertCount(t, pool, `SELECT count(*) FROM risk_events WHERE bot_id=$1 AND type='exchange.failure_threshold' AND severity='critical'`, 1, botID)
}

func TestLiveDuplicateAckFillFetchesVenueTrades(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	fee := decimal.MustParse("0.0001")
	fake.fee = &fee
	fake.feeCurrency = "BTC"
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, clientID, _, _ := latestOrder(t, pool, botID)
	if _, err := pool.Exec(ctx, `UPDATE orders SET exchange_order_id=NULL, status='pending' WHERE id=$1`, orderID); err != nil {
		t.Fatalf("simulate unknown outcome: %v", err)
	}
	fake.mu.Lock()
	order := fake.orders[clientID]
	order.Status = exchange.StatusFilled
	order.FilledQuantity = order.Quantity
	order.AveragePrice = order.Price
	fake.appendTradeLocked(order, order.Quantity)
	fake.orders[clientID] = order
	fake.duplicate = true
	fake.lookupMiss = true
	fake.mu.Unlock()

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("duplicate tick: %v", err)
	}
	base, quote, _, _ := botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.0999")) || !quote.Equals(decimal.MustParse("991")) {
		t.Fatalf("duplicate-ack fill inventory base=%s quote=%s, want 0.0999/991", base, quote)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)
}

func TestLiveCancelDeferredFillDoesNotCloseOrderAndReconcilesLater(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.2")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, _, _, status := latestOrder(t, pool, botID)
	if status != "open" {
		t.Fatalf("order status = %s, want open", status)
	}

	fake.mu.Lock()
	fake.cancelPartialFill = true
	fake.tradeErr = &exchange.Error{
		Type: exchange.ErrorConnection, Exchange: "binance", Operation: "myTrades", Message: "offline",
	}
	fake.mu.Unlock()

	payload, _ := json.Marshal(map[string]any{"order_id": orderID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err == nil {
		t.Fatal("cancel with deferred fill lookup: expected a retryable error")
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1`, orderID).Scan(&status); err != nil {
		t.Fatalf("read order status: %v", err)
	}
	if status != "open" {
		t.Fatalf("order status after deferred cancel = %s, want open", status)
	}
	var operatorCanceledAt *time.Time
	if err := pool.QueryRow(ctx,
		`SELECT gl.operator_canceled_at FROM orders o JOIN grid_levels gl ON gl.id = o.grid_level_id WHERE o.id = $1`,
		orderID,
	).Scan(&operatorCanceledAt); err != nil {
		t.Fatalf("read operator marker: %v", err)
	}
	if operatorCanceledAt != nil {
		t.Fatal("operator marker was set while fill reconciliation was deferred")
	}
	base, quote, _, _ := botInventory(t, pool, botID)
	if !base.IsZero() || !quote.Equals(decimal.MustParse("1000")) {
		t.Fatalf("inventory changed while fill was deferred: base=%s quote=%s", base, quote)
	}

	fake.mu.Lock()
	fake.tradeErr = nil
	fake.mu.Unlock()
	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile after trade lookup recovers: %v", err)
	}
	base, quote, _, _ = botInventory(t, pool, botID)
	if !base.Equals(decimal.MustParse("0.1")) || !quote.Equals(decimal.MustParse("991")) {
		t.Fatalf("reconciled inventory base=%s quote=%s, want 0.1/991", base, quote)
	}
	if err := pool.QueryRow(ctx, `SELECT status FROM orders WHERE id=$1`, orderID).Scan(&status); err != nil {
		t.Fatalf("read reconciled order status: %v", err)
	}
	if status != "canceled" {
		t.Fatalf("reconciled order status = %s, want canceled", status)
	}
	assertCount(t, pool, `SELECT count(*) FROM fills WHERE bot_id=$1 AND exchange <> 'paper'`, 1, botID)
}
