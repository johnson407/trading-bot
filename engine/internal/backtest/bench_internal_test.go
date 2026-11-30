package backtest

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

func benchmarkConfiguration() Configuration {
	return Configuration{
		BotID:             1,
		BotName:           "Benchmark bot",
		Exchange:          "binance",
		Symbol:            "BTC/USDT",
		StrategyKey:       "simple-grid",
		Timeframe:         Timeframe15m,
		StartAt:           time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		EndAt:             time.Date(2026, 11, 23, 0, 15, 0, 0, time.UTC),
		CapitalAllocation: decimal.MustParse("10000"),
		FeeRate:           decimal.MustParse("0.001"),
		StrategyConfiguration: map[string]any{
			"center_price":    "100",
			"spacing_type":    "arithmetic",
			"spacing_value":   "1",
			"order_quantity":  "1",
			"levels_per_side": json.Number("2"),
		},
		RiskLimits: RiskLimits{
			MaxPositionNotional: decimal.MustParse("100000"),
			MaxOpenOrders:       20,
			DailyLossLimit:      decimal.MustParse("100000"),
		},
	}
}

func benchmarkCandle(openTime time.Time, price string) Candle {
	value := decimal.MustParse(price)

	return Candle{
		OpenTime: openTime,
		Open:     value,
		High:     value,
		Low:      value,
		Close:    value,
		Volume:   decimal.MustParse("1"),
	}
}

func BenchmarkRunOneCandle(b *testing.B) {
	configuration := benchmarkConfiguration()
	candles := []Candle{benchmarkCandle(configuration.StartAt, "100")}
	engine := NewEngine()

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := engine.Run(configuration, candles, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLongReplayGridReplacements replays a long triangular price path so
// the grid fills and re-places opposite orders throughout the run. It exercises
// the order book, snapshot, and fill paths with a growing order history.
func BenchmarkLongReplayGridReplacements(b *testing.B) {
	configuration := benchmarkConfiguration()
	configuration.StrategyConfiguration["levels_per_side"] = json.Number("10")
	const candleCount = 16000
	configuration.EndAt = configuration.StartAt.Add(time.Duration(candleCount) * 15 * time.Minute)
	candles := benchmarkLongCandles(configuration, candleCount)
	engine := NewEngine(WithMaxFills(100000))

	b.ReportAllocs()
	b.ReportMetric(float64(candleCount), "candles/op")
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		result, err := engine.Run(configuration, candles, nil)
		if err != nil {
			b.Fatal(err)
		}
		if len(result.Fills) == 0 {
			b.Fatal("benchmark replay produced no fills")
		}
		b.ReportMetric(float64(len(result.Fills)), "fills/op")
	}
}

func benchmarkLongCandles(configuration Configuration, count int) []Candle {
	candles := make([]Candle, 0, count)
	price := 100
	direction := -1
	for index := 0; index < count; index++ {
		if price == 90 {
			direction = 1
		}
		if price == 110 {
			direction = -1
		}
		candles = append(candles, benchmarkCandle(
			configuration.StartAt.Add(time.Duration(index)*15*time.Minute),
			strconv.Itoa(price),
		))
		price += direction
	}

	return candles
}

func BenchmarkPersistCandles(b *testing.B) {
	dsn := os.Getenv("RUNTIME_TEST_DSN")
	if dsn == "" {
		b.Skip("set RUNTIME_TEST_DSN to run the PostgreSQL candle-insert benchmark")
	}

	ctx := b.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		b.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	configuration := benchmarkConfiguration()
	configuration.Symbol = "BENCH/USDT"
	candles := make([]Candle, 0, 100)
	for index := 0; index < 100; index++ {
		candles = append(candles, benchmarkCandle(configuration.StartAt.Add(time.Duration(index)*15*time.Minute), "100"))
	}

	store := NewStore(pool, NewEngine(), time.Minute, nil)
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM market_candles WHERE exchange=$1 AND symbol=$2 AND timeframe=$3`, configuration.Exchange, configuration.Symbol, string(configuration.Timeframe))
	}
	cleanup()
	b.Cleanup(cleanup)

	b.ReportAllocs()
	b.ReportMetric(float64(len(candles)), "candles/op")
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if err := store.persistCandles(ctx, configuration, candles); err != nil {
			b.Fatal(err)
		}
	}
}
