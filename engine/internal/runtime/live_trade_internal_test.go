package runtime

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

func liveTradeRuntime(client *parityClient, store *fakeLiveStore) *Runtime {
	now := func() time.Time { return time.Now().UTC() }
	logger := slog.New(slog.NewTextHandler(&discardWriter{}, nil))
	rt := &Runtime{
		now:                now,
		logger:             logger,
		commandStore:       fakeCommandStore{},
		liveTrading:        true,
		firstScheduled:     map[int64]time.Time{},
		riskEventNotBefore: map[riskEventKey]time.Time{},
		autoResumeBots:     map[int64]struct{}{},
	}
	rt.liveClients = func(context.Context, *Bot) (exchange.Client, error) { return client, nil }
	rt.liveExecutor = newLiveExecutor(store, rt.liveClients, true, time.Minute, now, logger)

	return rt
}

func liveTradeBot() *Bot {
	return &Bot{
		ID: 1, UserID: 1, Exchange: "binance", Symbol: "BTC/USDT",
		Mode: "live", Status: "running", DesiredStatus: "running",
		StrategyKey: "simple-grid", Quote: decimal.MustParse("1000"), FeeRate: decimal.MustParse("0.001"),
	}
}

func baseFeeTrade() exchange.Trade {
	fee := decimal.MustParse("0.0000002")
	return exchange.Trade{
		TradeID: "101", OrderID: "ex-1", Side: exchange.SideBuy,
		Price: decimal.MustParse("47042.06"), Quantity: decimal.MustParse("0.0002"),
		Fee: &fee, FeeCurrency: "BTC",
	}
}

func filledOrder() exchange.Order {
	return exchange.Order{
		ExchangeOrderID: "ex-1", ClientOrderID: "buy-1", Status: exchange.StatusFilled,
		Side: exchange.SideBuy, Price: decimal.MustParse("47042.06"),
		Quantity: decimal.MustParse("0.0002"), FilledQuantity: decimal.MustParse("0.0002"),
		AveragePrice: decimal.MustParse("47042.06"),
	}
}

func TestLiveApplyFetchesVenueTradesAndAppliesBaseFee(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{trades: []exchange.Trade{baseFeeTrade()}}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()

	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), filledOrder()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if client.tradeCalls != 1 {
		t.Fatalf("trade lookup calls = %d, want 1", client.tradeCalls)
	}
	if store.applied != 1 || len(store.appliedTrades) != 1 {
		t.Fatalf("applied = %d trades=%d, want 1/1", store.applied, len(store.appliedTrades))
	}
	if !bot.Base.Equals(decimal.MustParse("0.0001998")) {
		t.Fatalf("base = %s, want 0.0001998", bot.Base)
	}
	if !bot.Quote.Equals(decimal.MustParse("990.591588")) {
		t.Fatalf("quote = %s, want 990.591588", bot.Quote)
	}
	if !bot.Realized.Equals(decimal.MustParse("-0.009408412")) {
		t.Fatalf("realized = %s, want -0.009408412", bot.Realized)
	}
	if !bot.Fees.Equals(decimal.MustParse("0.009408412")) {
		t.Fatalf("fees = %s, want 0.009408412", bot.Fees)
	}
}

func TestLiveApplyDefersWhenTradeLookupFailsOrIsEmpty(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{tradeErr: &exchange.Error{
		Type: exchange.ErrorConnection, Exchange: "binance", Operation: "myTrades", Message: "offline",
	}}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()

	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), filledOrder()); !errors.Is(err, errLiveFillDeferred) {
		t.Fatalf("apply with trade failure error = %v, want deferred", err)
	}
	if client.tradeCalls != 1 || store.applyCalls != 0 {
		t.Fatalf("calls trade=%d store=%d, want 1/0", client.tradeCalls, store.applyCalls)
	}
	if !bot.Base.IsZero() || !bot.Quote.Equals(decimal.MustParse("1000")) {
		t.Fatalf("inventory changed on trade lookup failure: base=%s quote=%s", bot.Base, bot.Quote)
	}

	client.tradeErr = nil
	client.trades = nil
	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), filledOrder()); !errors.Is(err, errLiveFillDeferred) {
		t.Fatalf("apply with empty trades error = %v, want deferred", err)
	}
	if store.applyCalls != 0 || !bot.Base.IsZero() {
		t.Fatalf("empty trades applied: store calls=%d base=%s", store.applyCalls, bot.Base)
	}

	client.trades = []exchange.Trade{baseFeeTrade()}
	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), filledOrder()); err != nil {
		t.Fatalf("retry apply: %v", err)
	}
	if store.applyCalls != 1 || store.applied != 1 || !bot.Base.Equals(decimal.MustParse("0.0001998")) {
		t.Fatalf("retry did not apply once: store calls=%d applied=%d base=%s", store.applyCalls, store.applied, bot.Base)
	}
}

func TestLiveApplyDefersWhenTradesDoNotMatchFilledQuantity(t *testing.T) {
	store := &fakeLiveStore{}
	trade := baseFeeTrade()
	trade.Quantity = decimal.MustParse("0.0001")
	client := &parityClient{trades: []exchange.Trade{trade}}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()

	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), filledOrder()); !errors.Is(err, errLiveFillDeferred) {
		t.Fatalf("apply with mismatched trades error = %v, want deferred", err)
	}
	if store.applyCalls != 0 || !bot.Base.IsZero() {
		t.Fatalf("mismatched trades applied: store calls=%d base=%s", store.applyCalls, bot.Base)
	}
}

func TestLiveApplyDoesNotFabricateFallbackWhenTradesAreMissing(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{trades: nil}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()
	order := filledOrder()
	reported := decimal.MustParse("0.1")
	order.Fee = &reported
	order.FeeCurrency = "USDT"

	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), order); !errors.Is(err, errLiveFillDeferred) {
		t.Fatalf("apply with missing trades error = %v, want deferred", err)
	}
	if store.applyCalls != 0 || !bot.Base.IsZero() || !bot.Quote.Equals(decimal.MustParse("1000")) {
		t.Fatalf("fallback fee was fabricated: store calls=%d base=%s quote=%s", store.applyCalls, bot.Base, bot.Quote)
	}
}

func TestLiveApplyIsIdempotentForReplayedVenueTrade(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{trades: []exchange.Trade{baseFeeTrade()}}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()
	order := filledOrder()

	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), order); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if err := rt.liveExecutor.apply(context.Background(), nil, rt, bot, 1, decimal.Zero(), order); err != nil {
		t.Fatalf("replayed apply: %v", err)
	}
	if store.applied != 1 || len(store.appliedTrades) != 1 {
		t.Fatalf("replayed trade applied twice: applied=%d trades=%d", store.applied, len(store.appliedTrades))
	}
	if !bot.Base.Equals(decimal.MustParse("0.0001998")) {
		t.Fatalf("base after replay = %s, want 0.0001998", bot.Base)
	}
}

func TestLiveSyncDefersTradeLookupFailureWithoutFailing(t *testing.T) {
	order := filledOrder()
	store := &fakeLiveStore{openOrders: []openOrder{{
		ID: 1, ClientOrderID: order.ClientOrderID, ExchangeOrderID: order.ExchangeOrderID,
		Status: "open", FilledQuantity: decimal.Zero(),
	}}}
	client := &parityClient{
		openOrders: []exchange.Order{order},
		tradeErr: &exchange.Error{
			Type: exchange.ErrorConnection, Exchange: "binance", Operation: "myTrades", Message: "offline",
		},
	}
	rt := liveTradeRuntime(client, store)
	bot := liveTradeBot()

	if err := rt.liveExecutor.syncLocked(context.Background(), rt, bot, true); err != nil {
		t.Fatalf("sync with deferred trade lookup: %v", err)
	}
	if store.applyCalls != 0 || !bot.Base.IsZero() {
		t.Fatalf("deferred sync applied fill: store calls=%d base=%s", store.applyCalls, bot.Base)
	}

	client.tradeErr = nil
	client.trades = []exchange.Trade{baseFeeTrade()}
	if err := rt.liveExecutor.syncLocked(context.Background(), rt, bot, true); err != nil {
		t.Fatalf("retry sync: %v", err)
	}
	if store.applyCalls != 1 || store.applied != 1 || !bot.Base.Equals(decimal.MustParse("0.0001998")) {
		t.Fatalf("retry sync did not apply fill once: calls=%d applied=%d base=%s", store.applyCalls, store.applied, bot.Base)
	}
}
