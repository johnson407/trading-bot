package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func TestRecordPaperFillsBatchCommitsOnce(t *testing.T) {
	store := NewMemoryTickStore()
	runtime := &Runtime{tickStore: store, now: time.Now}
	bot := &Bot{
		ID:           1,
		UserID:       2,
		Base:         decimal.Zero(),
		Quote:        decimal.MustParse("1000"),
		AverageEntry: decimal.Zero(),
		Realized:     decimal.Zero(),
		Fees:         decimal.Zero(),
		FeeRate:      decimal.MustParse("0.001"),
	}
	order := openOrder{
		ClientOrderID:  "buy-90",
		Side:           "buy",
		Price:          decimal.MustParse("90"),
		Quantity:       decimal.MustParse("1"),
		FilledQuantity: decimal.Zero(),
		Status:         "open",
	}
	store.Seed(1, TickSnapshot{Bot: *bot})

	fills := []execution.Fill{{
		ClientOrderID: "buy-90",
		Side:          execution.SideBuy,
		Price:         decimal.MustParse("85"),
		Quantity:      decimal.MustParse("1"),
		Fee:           decimal.MustParse("0.085"),
		QuoteFee:      decimal.MustParse("0.085"),
	}}

	applied, err := runtime.recordPaperFillsBatch(context.Background(), bot, fills, map[string]openOrder{"buy-90": order})
	if err != nil {
		t.Fatalf("record paper fills: %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("applied fills = %d, want 1", len(applied))
	}

	commits := store.Commits(1)
	if len(commits) != 1 {
		t.Fatalf("commits = %d, want 1", len(commits))
	}
	change := commits[0]
	if len(change.Fills) != 1 {
		t.Fatalf("committed fills = %d, want 1", len(change.Fills))
	}
	if change.Inventory == nil {
		t.Fatal("inventory change was not committed")
	}
	if !change.Inventory.Base.Equals(decimal.MustParse("1")) {
		t.Fatalf("base = %s, want 1", change.Inventory.Base.String())
	}
	if !change.Inventory.Quote.Equals(decimal.MustParse("914.915")) {
		t.Fatalf("quote = %s, want 914.915", change.Inventory.Quote.String())
	}
	if len(change.Ledger) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(change.Ledger))
	}
	if !bot.Base.Equals(decimal.MustParse("1")) {
		t.Fatalf("bot base = %s, want 1", bot.Base.String())
	}
}

func TestSameStrategyState(t *testing.T) {
	state := strategy.State{Version: 1, Data: map[string]any{"armed": true}}
	if !sameStrategyState(state, state) {
		t.Fatal("identical strategy states compared unequal")
	}
	changed := strategy.State{Version: 2, Data: map[string]any{"armed": true}}
	if sameStrategyState(state, changed) {
		t.Fatal("different strategy versions compared equal")
	}
}

func TestRecordPaperFillsBatchGuardsAgainstRunningBalances(t *testing.T) {
	store := NewMemoryTickStore()
	runtime := &Runtime{tickStore: store, now: time.Now}
	bot := &Bot{
		ID:           1,
		UserID:       2,
		Symbol:       "BTC/USDT",
		Base:         decimal.Zero(),
		Quote:        decimal.MustParse("1000"),
		AverageEntry: decimal.Zero(),
		Realized:     decimal.Zero(),
		Fees:         decimal.Zero(),
		FeeRate:      decimal.Zero(),
	}
	first := openOrder{ClientOrderID: "buy-600-a", Side: "buy", Price: decimal.MustParse("600"), Quantity: decimal.MustParse("1"), FilledQuantity: decimal.Zero(), Status: "open"}
	second := openOrder{ClientOrderID: "buy-600-b", Side: "buy", Price: decimal.MustParse("600"), Quantity: decimal.MustParse("1"), FilledQuantity: decimal.Zero(), Status: "open"}
	store.Seed(1, TickSnapshot{Bot: *bot})

	fills := []execution.Fill{
		{ClientOrderID: "buy-600-a", Side: execution.SideBuy, Price: decimal.MustParse("600"), Quantity: decimal.MustParse("1"), Fee: decimal.Zero(), QuoteFee: decimal.Zero()},
		{ClientOrderID: "buy-600-b", Side: execution.SideBuy, Price: decimal.MustParse("600"), Quantity: decimal.MustParse("1"), Fee: decimal.Zero(), QuoteFee: decimal.Zero()},
	}
	applied, err := runtime.recordPaperFillsBatch(context.Background(), bot, fills, map[string]openOrder{"buy-600-a": first, "buy-600-b": second})
	if err != nil {
		t.Fatalf("record paper fills: %v", err)
	}
	if len(applied) != 1 {
		t.Fatalf("applied fills = %d, want 1", len(applied))
	}
	change := store.Commits(1)[0]
	if len(change.Fills) != 1 {
		t.Fatalf("committed fills = %d, want 1", len(change.Fills))
	}
	if change.Fills[0].FeeCurrency != "USDT" {
		t.Fatalf("fee currency = %q, want USDT", change.Fills[0].FeeCurrency)
	}
	if !bot.Quote.Equals(decimal.MustParse("400")) {
		t.Fatalf("quote = %s, want 400", bot.Quote.String())
	}
}
