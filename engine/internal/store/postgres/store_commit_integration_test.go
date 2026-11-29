package postgres

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
)

func TestCommitTickIsAtomicAndIdempotent(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("RUNTIME_TEST_DSN is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name,email,password,created_at,updated_at) VALUES ('Commit test',$1,'x',now(),now()) RETURNING id`,
		"commit-"+time.Now().Format("150405.000000000"),
	).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id,name,exchange,symbol,strategy_key,mode,status,desired_status,
		 capital_allocation,quote_inventory,fee_rate,tick_interval_seconds,settings,created_at,updated_at)
		 VALUES ($1,'Commit bot','binance','BTC/USDT','simple-grid','paper','running','running',
		 '1000','1000','0.001',1,'{}',now(),now()) RETURNING id`,
		userID,
	).Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id,strategy_key,configuration,state_version,created_at,updated_at)
		 VALUES ($1,'simple-grid','{}'::jsonb,0,now(),now())`, botID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO orders (bot_id,client_order_id,mode,side,type,price,quantity,filled_quantity,status,requested_at,opened_at,created_at,updated_at)
		 VALUES ($1,'c1','paper','buy','limit','100','1','0','open',now(),now(),now(),now())`, botID,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO risk_limits (scope,user_id,max_position_notional,max_open_orders,daily_loss_limit,created_at,updated_at)
		 VALUES ('user',$1,'1000000',100,'1000000',now(),now())`, userID,
	); err != nil {
		t.Fatal(err)
	}

	store := New(pool)
	change := runtime.TickChange{
		Fills: []execution.Fill{{
			ClientOrderID: "c1", Side: execution.SideBuy, Price: decimal.MustParse("100"),
			Quantity: decimal.MustParse("1"), Fee: decimal.MustParse("0.1"),
			FeeCurrency: "USDT", QuoteFee: decimal.MustParse("0.1"),
		}},
		Inventory: &runtime.InventoryChange{
			Base: decimal.MustParse("1"), Quote: decimal.MustParse("899.9"),
			AverageEntry: decimal.MustParse("100"), RealizedPnL: decimal.MustParse("-0.1"),
			Fees: decimal.MustParse("0.1"),
		},
		Ledger: []runtime.LedgerEntry{{
			FillClientOrderID: "c1", Side: "buy", Quantity: decimal.MustParse("1"),
			Price: decimal.MustParse("100"), BaseDelta: decimal.MustParse("1"),
			QuoteDelta: decimal.MustParse("-100.1"), BaseBalance: decimal.MustParse("1"),
			QuoteBalance: decimal.MustParse("899.9"), AverageEntry: decimal.MustParse("100"),
			RealizedPnL: decimal.MustParse("-0.1"),
		}},
	}

	if err := store.CommitTick(ctx, botID, change); err != nil {
		t.Fatal(err)
	}
	if err := store.CommitTick(ctx, botID, change); err != nil {
		t.Fatal(err)
	}

	var fills, ledger int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM fills WHERE bot_id=$1`, botID).Scan(&fills); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inventory_ledger_entries WHERE bot_id=$1`, botID).Scan(&ledger); err != nil {
		t.Fatal(err)
	}
	if fills != 1 || ledger != 1 {
		t.Fatalf("fills=%d ledger=%d, want 1/1", fills, ledger)
	}

	var base, quote, realized string
	if err := pool.QueryRow(ctx,
		`SELECT base_inventory::text, quote_inventory::text, realized_pnl::text FROM bots WHERE id=$1`, botID,
	).Scan(&base, &quote, &realized); err != nil {
		t.Fatal(err)
	}
	if decimal.MustParse(base).String() != decimal.MustParse("1").String() ||
		decimal.MustParse(quote).String() != decimal.MustParse("899.9").String() {
		t.Fatalf("inventory base=%s quote=%s", base, quote)
	}

	grid := &runtime.GridState{
		Center: decimal.MustParse("100"), Spacing: "arithmetic", SpacingVal: decimal.MustParse("10"),
		LevelCount: 2,
		Levels: []runtime.GridLevel{
			{Sequence: 1, Price: decimal.MustParse("90"), Side: runtime.SideBuy, State: runtime.LevelIdle},
			{Sequence: 2, Price: decimal.MustParse("110"), Side: runtime.SideSell, State: runtime.LevelIdle},
		},
	}
	day := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	if err := store.CommitTick(ctx, botID, runtime.TickChange{
		Grid:       &runtime.GridChange{Create: grid},
		RiskLimits: []runtime.RiskLimitChange{{Scope: "user", DayStart: day, DayStartRealizedPnL: decimal.MustParse("0.5")}},
		Activity:   []runtime.ActivityEvent{{Type: "test", Message: "committed", CreatedAt: time.Now()}},
	}); err != nil {
		t.Fatal(err)
	}

	var grids, activities int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM grids WHERE bot_id=$1`, botID).Scan(&grids); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM activity_logs WHERE bot_id=$1`, botID).Scan(&activities); err != nil {
		t.Fatal(err)
	}
	if grids != 1 || activities != 1 {
		t.Fatalf("grids=%d activities=%d, want 1/1", grids, activities)
	}

	// A failure before commit must roll the whole tick back.
	store.commitHook = func() error { return errors.New("forced") }
	if err := store.CommitTick(ctx, botID, change); err == nil {
		t.Fatal("expected forced commit failure")
	}
	store.commitHook = nil
	if err := store.CommitTick(ctx, botID, change); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM fills WHERE bot_id=$1`, botID).Scan(&fills); err != nil {
		t.Fatal(err)
	}
	if fills != 1 {
		t.Fatalf("fills=%d after rollback, want 1", fills)
	}
}
