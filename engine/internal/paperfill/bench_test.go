package paperfill_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/paperfill"
)

func BenchmarkQualifyingFills(b *testing.B) {
	orders := make([]paperfill.Order, 0, 100)
	for index := 0; index < 100; index++ {
		side := paperfill.SideBuy
		if index%2 == 1 {
			side = paperfill.SideSell
		}
		orders = append(orders, paperfill.Order{
			ClientOrderID:  "bench-order",
			Side:           side,
			Price:          decimal.FromInt(50 + index),
			Quantity:       decimal.MustParse("0.01"),
			FilledQuantity: decimal.Zero(),
			Status:         paperfill.StatusOpen,
		})
	}
	market := decimal.MustParse("75")
	rate := decimal.MustParse("0.001")

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		fills, err := paperfill.QualifyingFills(market, orders, rate)
		if err != nil {
			b.Fatal(err)
		}
		if len(fills) == 0 {
			b.Fatal("expected at least one fill")
		}
	}
}
