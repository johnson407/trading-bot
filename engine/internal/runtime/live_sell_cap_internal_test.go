package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func sellCapBot(base string) *Bot {
	bot := liveTradeBot()
	bot.Base = decimal.MustParse(base)
	bot.AverageEntry = decimal.MustParse("1000")
	bot.Realized = decimal.Zero()
	bot.Fees = decimal.Zero()
	bot.FeeRate = decimal.Zero()

	return bot
}

func sellCapLimits() *RiskLimits {
	return &RiskLimits{MaxOpenOrders: 20, MaxPositionNotional: decimal.MustParse("100000")}
}

func TestLivePlacementCapsSellToLocalFreeBaseFlooredToStep(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.0001998")},
	}}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("0.0001998")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 1 || len(client.placed) != 1 {
		t.Fatalf("placed = %d/%d, want 1/1", placed, len(client.placed))
	}
	if !client.placed[0].Quantity.Equals(decimal.MustParse("0.0001")) {
		t.Fatalf("submitted quantity = %s, want floored 0.0001", client.placed[0].Quantity)
	}
	if !store.placed[0].Quantity.Equals(decimal.MustParse("0.0001")) {
		t.Fatalf("persisted quantity = %s, want floored 0.0001", store.placed[0].Quantity)
	}
}

func TestLivePlacementCapsSellToVenueFreeBaseAndTracksBatch(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.00015")},
	}}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("1")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{
		{Side: strategy.SideSell, Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0001")},
		{Side: strategy.SideSell, Price: decimal.MustParse("20001"), Quantity: decimal.MustParse("0.0001")},
	}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 1 || len(client.placed) != 1 {
		t.Fatalf("placed = %d/%d, want 1/1 after venue free-base bound", placed, len(client.placed))
	}
}

func TestLivePlacementSkipsCappedSellBelowVenueMinimums(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.0001998")},
	}}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("0.0001998")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 {
		t.Fatalf("placed = %d/%d, want none below min notional", placed, len(client.placed))
	}
}

func TestLivePlacementUpdatesPendingSellWhenCapFallsBelowMinimums(t *testing.T) {
	store := &fakeLiveStore{existing: &intentOrder{
		ID: 7, ClientID: "pending-sell", Status: "pending",
		Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0002"),
	}}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("0.0001998")},
	}}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("0.0001998")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("10"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 {
		t.Fatalf("placed = %d/%d, want none below min notional", placed, len(client.placed))
	}
	if len(store.touchQuantities) != 1 || !store.touchQuantities[0].Equals(decimal.MustParse("0.0001")) {
		t.Fatalf("touched quantities = %v, want capped [0.0001]", store.touchQuantities)
	}
}

func TestLivePlacementDefersSellsWhenVenueBalanceUnavailable(t *testing.T) {
	store := &fakeLiveStore{}
	client := &parityClient{balanceErr: errors.New("balance endpoint offline")}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("0.0001998")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 0 || len(client.placed) != 0 || len(store.placed) != 0 {
		t.Fatalf("placed = %d client=%d store=%d, want no sell when balance unavailable", placed, len(client.placed), len(store.placed))
	}
}

func TestLivePlacementUpdatesPendingSellQuantityBeforeRetry(t *testing.T) {
	store := &fakeLiveStore{existing: &intentOrder{
		ID: 7, ClientID: "pending-sell", Status: "pending",
		Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0002"),
	}}
	client := &parityClient{
		balances: []exchange.Balance{{Asset: "BTC", Free: decimal.MustParse("0.0001998")}},
		lookupErr: &exchange.Error{
			Type: exchange.ErrorNotFound, Exchange: "binance", Operation: "fetchOrder", Message: "not found",
		},
	}
	rt := liveTradeRuntime(client, store)
	bot := sellCapBot("0.0001998")

	placed, err := rt.liveExecutor.place(context.Background(), rt, bot, &gridState{ID: 1}, []strategy.OrderIntent{{
		Side: strategy.SideSell, Price: decimal.MustParse("20000"), Quantity: decimal.MustParse("0.0002"),
	}}, nil, sellCapLimits())
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	if placed != 1 || len(client.placed) != 1 {
		t.Fatalf("placed = %d/%d, want 1/1", placed, len(client.placed))
	}
	if len(store.touchQuantities) != 1 || !store.touchQuantities[0].Equals(decimal.MustParse("0.0001")) {
		t.Fatalf("touched quantities = %v, want [0.0001]", store.touchQuantities)
	}
	if client.placed[0].ClientOrderID != "pending-sell" || !client.placed[0].Quantity.Equals(decimal.MustParse("0.0001")) {
		t.Fatalf("retried order = %q qty %s, want pending-sell qty 0.0001", client.placed[0].ClientOrderID, client.placed[0].Quantity)
	}
}
