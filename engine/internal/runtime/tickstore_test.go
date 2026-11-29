package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func TestMemoryTickStoreRoundTrip(t *testing.T) {
	store := NewMemoryTickStore()
	bot := Bot{ID: 42, Symbol: "BTC/USDT", StrategyKey: "simple-grid"}
	snapshot := TickSnapshot{
		Bot:      bot,
		Settings: BotSettings{"mark_price": "100"},
		StrategyConfig: StrategyConfig{
			Key:           "simple-grid",
			Configuration: []byte(`{"levels":2}`),
			State:         []byte(`{"armed":true}`),
			StateVersion:  3,
		},
		Grid: &GridState{
			ID:         7,
			Center:     decimal.MustParse("100"),
			LevelCount: 1,
			Levels: []GridLevel{{
				Sequence: 1,
				Price:    decimal.MustParse("90"),
				Side:     SideBuy,
				State:    LevelIdle,
			}},
		},
		OpenOrders: []Order{{ID: 1, ClientOrderID: "bot-42-1", Side: "buy", Status: "open"}},
		RiskLimits: RiskLimits{
			MaxOpenOrders:       20,
			MaxPositionNotional: decimal.MustParse("1000"),
			DailyLossLimit:      decimal.MustParse("100"),
		},
		AccountRisk: AccountRisk{DailyLossLimit: decimal.MustParse("250")},
	}
	store.Seed(42, snapshot)

	loaded, err := store.LoadTick(context.Background(), 42)
	if err != nil {
		t.Fatalf("load tick: %v", err)
	}
	if loaded.Bot.ID != 42 {
		t.Fatal("loaded bot ID does not match seeded snapshot")
	}
	if loaded.StrategyConfig.StateVersion != 3 {
		t.Fatalf("state version = %d, want 3", loaded.StrategyConfig.StateVersion)
	}
	if len(loaded.OpenOrders) != 1 || loaded.OpenOrders[0].ClientOrderID != "bot-42-1" {
		t.Fatalf("open orders = %+v", loaded.OpenOrders)
	}
	if !loaded.RiskLimits.DailyLossLimit.Equals(decimal.MustParse("100")) {
		t.Fatalf("daily loss limit = %s", loaded.RiskLimits.DailyLossLimit.String())
	}
}

func TestMemoryTickStoreMissingBot(t *testing.T) {
	store := NewMemoryTickStore()

	if _, err := store.LoadTick(context.Background(), 99); !errors.Is(err, ErrTickNotFound) {
		t.Fatalf("load missing bot error = %v, want ErrTickNotFound", err)
	}
}

func TestMemoryTickStoreRecordsCommit(t *testing.T) {
	store := NewMemoryTickStore()
	change := TickChange{
		Fills:    []execution.Fill{{ClientOrderID: "bot-42-1", Side: execution.SideBuy}},
		BotTimes: BotTimeChange{},
	}
	if err := store.CommitTick(context.Background(), 42, change); err != nil {
		t.Fatalf("commit tick: %v", err)
	}
	if len(store.Commits(42)) != 1 {
		t.Fatalf("commits = %d, want 1", len(store.Commits(42)))
	}
	if store.Commits(42)[0].StrategyState != nil {
		t.Fatal("nil strategy state should mean unchanged")
	}
}

func TestMemoryTickStoreDoesNotRecordFailedCommit(t *testing.T) {
	store := NewMemoryTickStore()
	store.CommitErr = errors.New("commit failed")

	if err := store.CommitTick(context.Background(), 42, TickChange{}); err == nil {
		t.Fatal("expected commit error")
	}
	if len(store.Commits(42)) != 0 {
		t.Fatal("failed commit was recorded")
	}
}
