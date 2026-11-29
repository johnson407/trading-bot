package runtime_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

func TestPaperTickParityWithSharedKernel(t *testing.T) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		t.Skip("set RUNTIME_TEST_DSN to run the PostgreSQL parity case")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	email := fmt.Sprintf("parity-paper-%d@example.test", time.Now().UnixNano())
	var userID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Parity paper', $1, 'x', now(), now())
		 RETURNING id`, email).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
	})

	var botID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 capital_allocation, quote_inventory, fee_rate, tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Parity paper bot', 'binance', 'BTC/USDT', 'simple-grid', 'paper', 'running', 'running',
		 '1000', '1000', '0.001', 1, '{}', now(), now())
		 RETURNING id`, userID).Scan(&botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, state_version, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, 1, now(), now())`,
		botID,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"1"}`,
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	market := &fixedMarket{price: "100"}
	trading := runtime.New(pool, market, slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)), runtime.WithTickStore(postgres.New(pool)))

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("setup tick: %v", err)
	}

	market.price = "85"
	// PostgreSQL timestamps have second precision; the paper-fill rule only
	// matches orders opened strictly before the current tick.
	time.Sleep(1100 * time.Millisecond)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("fill tick: %v", err)
	}

	var base, quote, average, realized, fees string
	if err := pool.QueryRow(ctx,
		`SELECT base_inventory::text, quote_inventory::text, average_entry_price::text,
		        realized_pnl::text, fees_paid::text
		 FROM bots WHERE id=$1`, botID,
	).Scan(&base, &quote, &average, &realized, &fees); err != nil {
		t.Fatalf("read bot inventory: %v", err)
	}

	for _, check := range []struct {
		name string
		got  string
		want string
	}{
		{name: "base inventory", got: base, want: "1"},
		{name: "quote inventory", got: quote, want: "914.915"},
		{name: "average entry", got: average, want: "85"},
		{name: "realized P&L", got: realized, want: "-0.085"},
		{name: "fees paid", got: fees, want: "0.085"},
	} {
		if !decimal.MustParse(check.got).Equals(decimal.MustParse(check.want)) {
			t.Fatalf("%s = %s, want %s", check.name, check.got, check.want)
		}
	}

	var fillCount int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM fills WHERE bot_id=$1`, botID,
	).Scan(&fillCount); err != nil {
		t.Fatalf("count fills: %v", err)
	}
	if fillCount != 1 {
		t.Fatalf("fills = %d, want 1", fillCount)
	}

	var side, price, quantity, fee string
	if err := pool.QueryRow(ctx,
		`SELECT side, price::text, quantity::text, fee::text
		 FROM fills WHERE bot_id=$1 ORDER BY id LIMIT 1`, botID,
	).Scan(&side, &price, &quantity, &fee); err != nil {
		t.Fatalf("read fill: %v", err)
	}
	if side != "buy" {
		t.Fatalf("fill side = %s, want buy", side)
	}
	for _, check := range []struct {
		name string
		got  string
		want string
	}{
		{name: "fill price", got: price, want: "85"},
		{name: "fill quantity", got: quantity, want: "1"},
		{name: "fill fee", got: fee, want: "0.085"},
	} {
		if !decimal.MustParse(check.got).Equals(decimal.MustParse(check.want)) {
			t.Fatalf("%s = %s, want %s", check.name, check.got, check.want)
		}
	}
}
