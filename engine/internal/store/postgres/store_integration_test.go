package postgres_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

func TestLoadTickReturnsOneSnapshot(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("RUNTIME_TEST_DSN is not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name,email,password,created_at,updated_at)
		 VALUES ('LoadTick test',$1,'x',now(),now()) RETURNING id`,
		"load-tick-"+time.Now().Format("20060102150405.000000000"),
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, userID); err != nil {
			t.Errorf("cleanup user: %v", err)
		}
	})

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (
			user_id,name,exchange,symbol,strategy_key,mode,status,desired_status,
			capital_allocation,base_inventory,quote_inventory,average_entry_price,realized_pnl,fees_paid,
			fee_rate,tick_interval_seconds,last_tick_at,last_successful_tick_at,last_error,settings,
			stop_loss_percent,take_profit_percent,range_low,range_high,created_at,updated_at
		 ) VALUES (
			$1,'Snapshot bot','binance','BTC/USDT','simple-grid','paper','running','running',
			'1000','0.5','750','100','2.5','0.25','0.001',10,now(),now(),'','{"mark_price":"100"}',
			'5','10','80','120',now(),now()
		 ) RETURNING id`,
		userID,
	).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id,strategy_key,configuration,state,state_version,created_at,updated_at)
		 VALUES ($1,'simple-grid',$2::jsonb,$3::jsonb,7,now(),now())`,
		botID,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"1"}`,
		`{"version":7,"data":{"armed":true}}`,
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	var gridID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO grids (bot_id,center_price,spacing_type,level_count,spacing_value,status,created_at,updated_at)
		 VALUES ($1,'100','arithmetic',3,'10','active',now(),now()) RETURNING id`,
		botID,
	).Scan(&gridID); err != nil {
		t.Fatalf("insert grid: %v", err)
	}

	for sequence, price := range map[int]string{1: "90", 2: "100", 3: "110"} {
		side := "buy"
		if sequence == 3 {
			side = "sell"
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO grid_levels (grid_id,sequence,price,side,state,created_at,updated_at)
			 VALUES ($1,$2,$3,$4,'idle',now(),now())`,
			gridID, sequence, price, side,
		); err != nil {
			t.Fatalf("insert grid level: %v", err)
		}
	}

	var openLevelID int64
	if err := pool.QueryRow(ctx,
		`SELECT id FROM grid_levels WHERE grid_id=$1 AND sequence=1`, gridID,
	).Scan(&openLevelID); err != nil {
		t.Fatalf("read level id: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO orders (
			bot_id,grid_id,grid_level_id,client_order_id,mode,side,type,price,quantity,
			filled_quantity,status,opened_at,created_at,updated_at
		 ) VALUES ($1,$2,$3,'pending-1','paper','buy','limit','90','1','0','pending',now(),now(),now())`,
		botID, gridID, nil,
	); err != nil {
		t.Fatalf("insert pending order: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO orders (
			bot_id,grid_id,grid_level_id,client_order_id,mode,side,type,price,quantity,
			filled_quantity,status,opened_at,created_at,updated_at
		 ) VALUES ($1,$2,$3,'open-1','paper','buy','limit','90','1','0.25','open',now(),now(),now())`,
		botID, gridID, openLevelID,
	); err != nil {
		t.Fatalf("insert open order: %v", err)
	}

	dayStart := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx,
		`INSERT INTO risk_limits (scope,user_id,max_position_notional,max_open_orders,daily_loss_limit,day_start,day_start_realized_pnl,created_at,updated_at)
		 VALUES ('user',$1,'500',7,'25',$2,'3.5',now(),now())`,
		userID, dayStart,
	); err != nil {
		t.Fatalf("insert risk limit: %v", err)
	}

	snapshot, err := postgres.New(pool).LoadTick(ctx, botID)
	if err != nil {
		t.Fatalf("LoadTick: %v", err)
	}

	if snapshot.Bot.ID != botID || snapshot.Bot.UserID != userID {
		t.Fatalf("bot identity = %d/%d, want %d/%d", snapshot.Bot.ID, snapshot.Bot.UserID, botID, userID)
	}
	if snapshot.Bot.Status != "running" || snapshot.Bot.DesiredStatus != "running" {
		t.Fatalf("status = %q/%q", snapshot.Bot.Status, snapshot.Bot.DesiredStatus)
	}
	if !snapshot.Bot.Capital.Equals(decimal.MustParse("1000")) ||
		!snapshot.Bot.Base.Equals(decimal.MustParse("0.5")) ||
		!snapshot.Bot.Quote.Equals(decimal.MustParse("750")) ||
		!snapshot.Bot.AverageEntry.Equals(decimal.MustParse("100")) ||
		!snapshot.Bot.Realized.Equals(decimal.MustParse("2.5")) ||
		!snapshot.Bot.Fees.Equals(decimal.MustParse("0.25")) ||
		!snapshot.Bot.FeeRate.Equals(decimal.MustParse("0.001")) {
		t.Fatalf("bot decimals were not loaded: %+v", snapshot.Bot)
	}
	if snapshot.Bot.TickInterval != 10 || snapshot.Bot.LastTickAt == nil || snapshot.Bot.LastSuccessfulAt == nil {
		t.Fatalf("bot times were not loaded: %+v", snapshot.Bot)
	}
	if snapshot.Bot.StopLossPercent == nil || !decimal.MustParse(*snapshot.Bot.StopLossPercent).Equals(decimal.MustParse("5")) {
		t.Fatalf("stop loss = %v", snapshot.Bot.StopLossPercent)
	}
	if snapshot.Settings["mark_price"] != "100" {
		t.Fatalf("settings = %+v", snapshot.Settings)
	}
	if snapshot.StrategyConfig.Key != "simple-grid" || snapshot.StrategyConfig.StateVersion != 7 {
		t.Fatalf("strategy config = %+v", snapshot.StrategyConfig)
	}
	if len(snapshot.StrategyConfig.Configuration) == 0 || len(snapshot.StrategyConfig.State) == 0 {
		t.Fatalf("strategy config bytes are empty")
	}
	if snapshot.Grid == nil || snapshot.Grid.ID != gridID || snapshot.Grid.LevelCount != 3 || len(snapshot.Grid.Levels) != 3 {
		t.Fatalf("grid = %+v", snapshot.Grid)
	}
	if snapshot.Grid.Levels[0].Sequence != 1 || !snapshot.Grid.Levels[0].Price.Equals(decimal.MustParse("90")) {
		t.Fatalf("grid levels = %+v", snapshot.Grid.Levels)
	}
	if len(snapshot.OpenOrders) != 2 {
		t.Fatalf("open orders = %+v", snapshot.OpenOrders)
	}
	if snapshot.OpenOrders[1].ClientOrderID != "open-1" || snapshot.OpenOrders[1].Sequence == nil || *snapshot.OpenOrders[1].Sequence != 1 {
		t.Fatalf("open order sequence = %+v", snapshot.OpenOrders[1])
	}
	if snapshot.RiskLimits.MaxOpenOrders != 7 ||
		!snapshot.RiskLimits.MaxPositionNotional.Equals(decimal.MustParse("500")) ||
		!snapshot.RiskLimits.DailyLossLimit.Equals(decimal.MustParse("25")) {
		t.Fatalf("risk limits = %+v", snapshot.RiskLimits)
	}
	if !snapshot.AccountRisk.DailyLossLimit.Equals(decimal.MustParse("25")) ||
		!snapshot.AccountRisk.DayStartRealizedPnL.Equals(decimal.MustParse("3.5")) ||
		!snapshot.AccountRisk.DayStart.Equal(dayStart) {
		t.Fatalf("account risk = %+v", snapshot.AccountRisk)
	}
}

func TestLoadTickNormalizesEmptySettings(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("RUNTIME_TEST_DSN is not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name,email,password,created_at,updated_at)
		 VALUES ('Empty settings test',$1,'x',now(),now()) RETURNING id`,
		"empty-settings-"+time.Now().Format("20060102150405.000000000"),
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, userID); err != nil {
			t.Errorf("cleanup user: %v", err)
		}
	})

	store := postgres.New(pool)
	for _, settings := range []any{"[]", nil} {
		var botID int64
		if err := pool.QueryRow(ctx,
			`INSERT INTO bots (
				user_id,name,exchange,symbol,strategy_key,mode,status,desired_status,
				capital_allocation,quote_inventory,fee_rate,tick_interval_seconds,settings,created_at,updated_at
			 ) VALUES ($1,'Empty settings bot','binance','BTC/USDT','simple-grid','paper','running','running',
				'1000','1000','0',10,$2::jsonb,now(),now()) RETURNING id`,
			userID, settings,
		).Scan(&botID); err != nil {
			t.Fatalf("insert bot with settings %v: %v", settings, err)
		}

		snapshot, err := store.LoadTick(ctx, botID)
		if err != nil {
			t.Fatalf("LoadTick settings %v: %v", settings, err)
		}
		if snapshot.Settings == nil {
			t.Fatalf("settings %v loaded as nil map", settings)
		}
		if len(snapshot.Settings) != 0 {
			t.Fatalf("settings %v loaded as %v, want empty", settings, snapshot.Settings)
		}
	}
}
