package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func TestPortfolioApplyBuyWithBaseFeeReceivesNetBaseAndExpensesFee(t *testing.T) {
	portfolio := execution.Portfolio{Base: decimal.Zero(), Quote: d("1000")}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideBuy,
		Price:    d("100"),
		Quantity: d("2"),
		BaseFee:  d("0.02"),
		QuoteFee: d("0.2"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("1.98"))
	assertDecimal(t, "quote", portfolio.Quote, d("799.8"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("100"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("-2.2"))
	assertDecimal(t, "fees", portfolio.Fees, d("2.2"))
}

func TestPortfolioApplyBuyWithBaseFeeUsesNetBaseForExistingAverage(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("1"),
		Quote:        d("1000"),
		AverageEntry: d("100"),
	}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideBuy,
		Price:    d("200"),
		Quantity: d("2"),
		BaseFee:  d("0.5"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("2.5"))
	assertDecimal(t, "quote", portfolio.Quote, d("600"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("160"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("-100"))
	assertDecimal(t, "fees", portfolio.Fees, d("100"))
}

func TestPortfolioApplySellWithBaseFeeDisposesQuantityPlusFee(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("2"),
		Quote:        d("800"),
		AverageEntry: d("100"),
	}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideSell,
		Price:    d("110"),
		Quantity: d("1"),
		BaseFee:  d("0.1"),
		QuoteFee: d("0.11"),
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("0.9"))
	assertDecimal(t, "quote", portfolio.Quote, d("909.89"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("100"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("-0.11"))
	assertDecimal(t, "fees", portfolio.Fees, d("11.11"))
}

func TestPortfolioApplyRejectsSellWhoseBaseFeeExceedsInventory(t *testing.T) {
	portfolio := execution.Portfolio{Base: d("1"), Quote: d("1000"), AverageEntry: d("100")}

	if err := portfolio.Apply(execution.Fill{
		Side:     execution.SideSell,
		Price:    d("110"),
		Quantity: d("0.95"),
		BaseFee:  d("0.1"),
	}); err == nil {
		t.Fatal("expected an error when the sell plus base fee exceeds inventory")
	}
}

func TestPortfolioApplyRejectsBuyWhoseBaseFeeConsumesQuantity(t *testing.T) {
	for _, fee := range []string{"1", "1.1"} {
		portfolio := execution.Portfolio{Quote: d("1000")}
		if err := portfolio.Apply(execution.Fill{
			Side:     execution.SideBuy,
			Price:    d("100"),
			Quantity: d("1"),
			BaseFee:  d(fee),
		}); err == nil {
			t.Fatalf("expected an error for base fee %s", fee)
		}
	}
}

func TestPortfolioApplyThirdAssetFeeIsRecordOnly(t *testing.T) {
	portfolio := execution.Portfolio{
		Base:         d("1"),
		Quote:        d("1000"),
		AverageEntry: d("100"),
		RealizedPnL:  d("5"),
		Fees:         d("0.5"),
	}

	if err := portfolio.Apply(execution.Fill{
		Side:        execution.SideBuy,
		Price:       d("100"),
		Quantity:    d("1"),
		Fee:         d("0.01"),
		FeeCurrency: "BNB",
	}); err != nil {
		t.Fatal(err)
	}

	assertDecimal(t, "base", portfolio.Base, d("2"))
	assertDecimal(t, "quote", portfolio.Quote, d("900"))
	assertDecimal(t, "average entry", portfolio.AverageEntry, d("100"))
	assertDecimal(t, "realized", portfolio.RealizedPnL, d("5"))
	assertDecimal(t, "fees", portfolio.Fees, d("0.5"))
}
