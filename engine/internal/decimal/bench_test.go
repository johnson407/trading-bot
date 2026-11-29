package decimal_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

func BenchmarkArithmetic(b *testing.B) {
	left := decimal.MustParse("12345.678901234567")
	right := decimal.MustParse("0.001234567890")

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		sum := left.Add(right)
		product := sum.Mul(right)
		if _, err := product.Div(right); err != nil {
			b.Fatal(err)
		}
		_ = product.String()
	}
}
