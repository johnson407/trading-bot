package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func d(value string) decimal.Decimal {
	return decimal.MustParse(value)
}

func assertDecimal(t *testing.T, label string, got, want decimal.Decimal) {
	t.Helper()

	if !got.Equals(want) {
		t.Fatalf("%s = %s, want %s", label, got, want)
	}
}

func TestPortfolioApplyBuyUpdatesInventoryAndAverage(t *testing.T) {
	portfolio := execution.Portfolio{Base: decimal.Zero(), Quote: d("1000")}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideBuy,
		Price:    d("100"),
		Quantity: d("2"),
		QuoteFee: d("0.2"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("2"))
	assertDecimal(t, "quote", portfolio.Quote, d("799.8"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("100"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("-0.2"))
	assertDecimal(t, "fees", portfolio.Fees, d("0.2"))
}

func TestPortfolioApplySellRealizesProfitAndFees(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("2"),
		Quote:        d("800"),
		AverageEntry: d("100"),
	}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideSell,
		Price:    d("110"),
		Quantity: d("1"),
		QuoteFee: d("0.11"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("1"))
	assertDecimal(t, "quote", portfolio.Quote, d("909.89"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("100"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("9.89"))
	assertDecimal(t, "fees", portfolio.Fees, d("0.11"))
}

func TestPortfolioApplySellAllClearsAverageEntry(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("1"),
		Quote:        d("900"),
		AverageEntry: d("100"),
	}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideSell,
		Price:    d("110"),
		Quantity: d("1"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, decimal.Zero())
	assertDecimal(t, "average entry", portfolio.AverageEntry, decimal.Zero())
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("10"))
}

func TestPortfolioEquityAndUnrealized(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("2"),
		Quote:        d("800"),
		AverageEntry: d("100"),
	}

	assertDecimal(t, "equity", portfolio.Equity(d("110")), d("1020"))
	assertDecimal(t, "unrealized", portfolio.Unrealized(d("110")), d("20"))

	flat := execution.Portfolio{Quote: d("800")}
	assertDecimal(t, "flat unrealized", flat.Unrealized(d("110")), decimal.Zero())
}

func TestPortfolioApplyRejectsOversell(t *testing.T) {
	portfolio := execution.Portfolio{Base: d("1"), Quote: d("1000"), AverageEntry: d("100")}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideSell,
		Price:    d("110"),
		Quantity: d("2"),
	}); err == nil {
		t.Fatal("expected an error when selling more base than is available")
	}
}

func TestPortfolioApplyRejectsUnknownSide(t *testing.T) {
	portfolio := execution.Portfolio{Quote: d("1000")}

	if err := portfolio.Apply(execution.Fill{Side: "hold"}); err == nil {
		t.Fatal("expected an error for an unknown side")
	}
}
