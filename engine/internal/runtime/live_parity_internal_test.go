package runtime

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

// fakeLiveStore is the no-database venue store used by the executor parity
// case. It records placements and applies venue fills with the shared kernel.
type fakeLiveStore struct {
	placed          []strategy.OrderIntent
	lastOrderID     int64
	lastClientID    string
	applied         int
	applyCalls      int
	appliedTrades   []exchange.Trade
	appliedFillIDs  []string
	seen            map[string]bool
	legacyConflict  bool
	existing        *intentOrder
	touchQuantities []decimal.Decimal
	openOrders      []openOrder
	levelIDs        map[int]int64
}

func (s *fakeLiveStore) LatestIntentOrder(context.Context, int64, int64, strategy.OrderIntent) (*intentOrder, error) {
	return s.existing, nil
}

func (s *fakeLiveStore) NextGeneration(context.Context, int64, int64, strategy.OrderIntent) (int, error) {
	return 1, nil
}

func (s *fakeLiveStore) PersistLiveIntent(_ context.Context, _ *Bot, _ *gridState, _ *int64, intent strategy.OrderIntent, clientID string) (int64, bool, error) {
	s.placed = append(s.placed, intent)
	s.lastOrderID = int64(len(s.placed))
	s.lastClientID = clientID
	return s.lastOrderID, true, nil
}

func (s *fakeLiveStore) LivePlacementAllowed(context.Context, int64) (bool, error) { return true, nil }

func (s *fakeLiveStore) GridLevelID(_ context.Context, _ int64, sequence int) (int64, bool, error) {
	id, ok := s.levelIDs[sequence]
	if !ok {
		return 0, false, nil
	}
	return id, true, nil
}

func (s *fakeLiveStore) TouchPendingOrder(_ context.Context, _ int64, quantity decimal.Decimal) error {
	s.touchQuantities = append(s.touchQuantities, quantity)
	return nil
}

func (s *fakeLiveStore) RejectLiveOrder(context.Context, int64, string) error { return nil }

func (s *fakeLiveStore) RecordLivePlacementFailure(context.Context, int64, string) (int, error) {
	return 0, nil
}

func (s *fakeLiveStore) LoadRiskLimits(context.Context, int64, int64) (int, decimal.Decimal) {
	return 20, decimal.MustParse("1000")
}

func (s *fakeLiveStore) ApplyLiveCancel(ctx context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error) {
	return s.ApplyLiveOrder(ctx, bot, orderID, previousFilled, remote, trades)
}

func (s *fakeLiveStore) ApplyLiveOrder(_ context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error) {
	s.applyCalls++
	if s.legacyConflict {
		return false, ErrLegacyFillConflict
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	filtered := make([]exchange.Trade, 0, len(trades))
	for _, trade := range trades {
		id := liveTradeFillID(remote.ClientOrderID, trade.TradeID)
		if s.seen[id] {
			continue
		}
		s.seen[id] = true
		s.appliedFillIDs = append(s.appliedFillIDs, id)
		filtered = append(filtered, trade)
	}
	if len(filtered) == 0 {
		return false, nil
	}

	change := BuildLiveOrderChange(bot, orderID, previousFilled, remote, filtered)
	if change.Err != nil {
		return false, change.Err
	}
	for _, fill := range change.Fills {
		bot.Base, bot.Quote, bot.AverageEntry, bot.Realized, bot.Fees = fill.Base, fill.Quote, fill.AverageEntry, fill.RealizedPnL, fill.Fees
	}
	s.appliedTrades = append(s.appliedTrades, filtered...)
	s.applied += len(change.Fills)
	return len(change.Fills) > 0, nil
}

func (s *fakeLiveStore) CloseMissingLiveOrder(context.Context, int64, *int64, string, string) error {
	return nil
}

func (s *fakeLiveStore) RunningLiveBotIDs(context.Context) ([]int64, error) { return nil, nil }

func (s *fakeLiveStore) OpenOrders(context.Context, int64) ([]openOrder, error) {
	return s.openOrders, nil
}

type parityClient struct {
	placed     []exchange.PlaceRequest
	trades     []exchange.Trade
	tradeErr   error
	tradeCalls int
	balances   []exchange.Balance
	balanceErr error
	lookupErr  error
	openOrders []exchange.Order
	rulesCalls int
}

func (c *parityClient) Exchange() string { return "binance" }

func (c *parityClient) PlaceLimit(_ context.Context, request exchange.PlaceRequest) (exchange.Order, error) {
	c.placed = append(c.placed, request)
	return exchange.Order{
		ExchangeOrderID: "ex-" + request.ClientOrderID, ClientOrderID: request.ClientOrderID,
		Status: exchange.StatusOpen, Side: request.Side, Price: request.Price,
		Quantity: request.Quantity, FilledQuantity: decimal.Zero(), AveragePrice: request.Price,
	}, nil
}

func (c *parityClient) Cancel(context.Context, string, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (c *parityClient) Order(context.Context, string, string) (exchange.Order, error) {
	return exchange.Order{}, nil
}

func (c *parityClient) OrderByClientID(context.Context, string, string) (exchange.Order, error) {
	if c.lookupErr != nil {
		return exchange.Order{}, c.lookupErr
	}
	return exchange.Order{}, nil
}

func (c *parityClient) OpenOrders(context.Context, string) ([]exchange.Order, error) {
	return c.openOrders, nil
}

func (c *parityClient) OrderTrades(context.Context, string, string) ([]exchange.Trade, error) {
	c.tradeCalls++
	if c.tradeErr != nil {
		return nil, c.tradeErr
	}
	return c.trades, nil
}

func (c *parityClient) Rules(context.Context, string) (exchange.Rules, error) {
	c.rulesCalls++

	return exchange.Rules{Symbol: "BTC/USDT", MinAmount: decimal.MustParse("0.0001"), MinNotional: decimal.MustParse("1"), PricePrecision: 2, AmountPrecision: 4}, nil
}

func (c *parityClient) Balances(context.Context) ([]exchange.Balance, error) {
	if c.balanceErr != nil {
		return nil, c.balanceErr
	}
	return c.balances, nil
}

type fakeCommandStore struct{}

func (fakeCommandStore) SetStatus(context.Context, StatusChange) error { return nil }
func (fakeCommandStore) Pause(context.Context, PauseChange) error      { return nil }
func (fakeCommandStore) RecordRiskEvent(context.Context, int64, int64, string, string, string, []byte) error {
	return nil
}
func (fakeCommandStore) RecordActivity(context.Context, int64, int64, string, string, string, []byte) error {
	return nil
}
func (fakeCommandStore) KillSwitchBots(context.Context, int64) ([]int64, error) { return nil, nil }
func (fakeCommandStore) RunningCount(context.Context) (int, error)              { return 0, nil }

func TestLiveExecutorVenueParityWithoutDatabase(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{}
	now := func() time.Time { return time.Now().UTC() }
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	rt := &Runtime{
		now:          now,
		logger:       logger,
		commandStore: fakeCommandStore{},
		liveTrading:  true,
	}
	rt.liveClients = func(context.Context, *Bot) (exchange.Client, error) { return client, nil }
	rt.liveExecutor = newLiveExecutor(store, rt.liveClients, true, time.Minute, now, logger)

	bot := &Bot{
		ID: 1, UserID: 1, Exchange: "binance", Symbol: "BTC/USDT",
		Mode: "live", Status: "running", DesiredStatus: "running",
		StrategyKey: "simple-grid", Quote: decimal.MustParse("1000"), FeeRate: decimal.MustParse("0.001"),
	}
	grid := &gridState{ID: 1}
	limits := &RiskLimits{MaxOpenOrders: 20, MaxPositionNotional: decimal.MustParse("1000")}

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, grid, []strategy.OrderIntent{{
		Side: strategy.SideBuy, Price: decimal.MustParse("100"), Quantity: decimal.MustParse("1"),
	}}, nil, limits)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 1 || len(store.placed) != 1 || len(client.placed) != 1 {
		t.Fatalf("placed = %d/%d/%d, want 1", placed, len(store.placed), len(client.placed))
	}

	fee := decimal.MustParse("0.095")
	client.trades = []exchange.Trade{{
		TradeID: "1", Side: exchange.SideBuy, Price: decimal.MustParse("95"),
		Quantity: decimal.MustParse("1"), Fee: &fee, FeeCurrency: "USDT",
	}}
	fill := exchange.Order{
		ClientOrderID: store.lastClientID, ExchangeOrderID: "ex-" + store.lastClientID,
		Status: exchange.StatusFilled, Side: exchange.SideBuy,
		Price: decimal.MustParse("95"), AveragePrice: decimal.MustParse("95"),
		Quantity: decimal.MustParse("1"), FilledQuantity: decimal.MustParse("1"),
		Fee: &fee, FeeCurrency: "USDT",
	}
	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, store.lastOrderID, decimal.Zero(), fill); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if store.applied != 1 {
		t.Fatalf("applied fills = %d, want 1", store.applied)
	}
	for _, check := range []struct {
		name      string
		got, want decimal.Decimal
	}{
		{"base", bot.Base, decimal.MustParse("1")},
		{"quote", bot.Quote, decimal.MustParse("904.905")},
		{"realized", bot.Realized, decimal.MustParse("-0.095")},
		{"fees", bot.Fees, decimal.MustParse("0.095")},
	} {
		if !check.got.Equals(check.want) {
			t.Fatalf("%s = %s, want %s", check.name, check.got, check.want)
		}
	}
}
