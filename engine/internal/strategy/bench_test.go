package strategy_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func BenchmarkBuildLevelsArithmetic(b *testing.B) {
	center := decimal.MustParse("100")
	spacing := decimal.MustParse("0.5")

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		levels, err := strategy.BuildLevels("simple-grid", center, strategy.SpacingArithmetic, spacing, 50)
		if err != nil {
			b.Fatal(err)
		}
		if len(levels) != 100 {
			b.Fatalf("levels = %d, want 100", len(levels))
		}
	}
}

func BenchmarkBuildLevelsGeometric(b *testing.B) {
	center := decimal.MustParse("100")
	spacing := decimal.MustParse("0.99")

	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		levels, err := strategy.BuildLevels("simple-grid", center, strategy.SpacingGeometric, spacing, 50)
		if err != nil {
			b.Fatal(err)
		}
		if len(levels) != 100 {
			b.Fatalf("levels = %d, want 100", len(levels))
		}
	}
}
