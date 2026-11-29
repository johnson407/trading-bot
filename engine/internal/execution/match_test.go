package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func TestMatchBuyAndSellCross(t *testing.T) {
	fills := execution.Match([]execution.Order{
		{ClientOrderID: "buy", Side: execution.SideBuy, Price: d("100"), Quantity: d("2")},
		{ClientOrderID: "sell", Side: execution.SideSell, Price: d("100"), Quantity: d("2")},
	}, execution.PricePath{Last: d("100")}, d("0.001"))

	if len(fills) != 2 {
		t.Fatalf("fills = %d, want 2", len(fills))
	}
	assertDecimal(t, "buy price", fills[0].Price, d("100"))
	assertDecimal(t, "buy fee", fills[0].Fee, d("0.2"))
	assertDecimal(t, "buy quote fee", fills[0].QuoteFee, d("0.2"))
	assertDecimal(t, "sell price", fills[1].Price, d("100"))
}

func TestMatchUsesBetterOfLimitAndObserved(t *testing.T) {
	buy := execution.Match([]execution.Order{
		{ClientOrderID: "buy", Side: execution.SideBuy, Price: d("100"), Quantity: d("1")},
	}, execution.PricePath{Last: d("95")}, decimal.Zero())
	if len(buy) != 1 || !buy[0].Price.Equals(d("95")) {
		t.Fatalf("expected a gap-through buy to fill at 95, got %+v", buy)
	}

	sell := execution.Match([]execution.Order{
		{ClientOrderID: "sell", Side: execution.SideSell, Price: d("100"), Quantity: d("1")},
	}, execution.PricePath{Last: d("105")}, decimal.Zero())
	if len(sell) != 1 || !sell[0].Price.Equals(d("105")) {
		t.Fatalf("expected a gap-through sell to fill at 105, got %+v", sell)
	}
}

func TestMatchNoCross(t *testing.T) {
	fills := execution.Match([]execution.Order{
		{ClientOrderID: "buy", Side: execution.SideBuy, Price: d("90"), Quantity: d("1")},
		{ClientOrderID: "sell", Side: execution.SideSell, Price: d("110"), Quantity: d("1")},
	}, execution.PricePath{Last: d("100")}, decimal.Zero())

	if len(fills) != 0 {
		t.Fatalf("expected no fills, got %+v", fills)
	}
}

func TestMatchFillsRemainingQuantityAndPrioritizesNearest(t *testing.T) {
	fills := execution.Match([]execution.Order{
		{ClientOrderID: "far", Side: execution.SideBuy, Price: d("98"), Quantity: d("1")},
		{ClientOrderID: "partial", Side: execution.SideBuy, Price: d("100"), Quantity: d("3"), FilledQuantity: d("1")},
		{ClientOrderID: "near", Side: execution.SideBuy, Price: d("99"), Quantity: d("1")},
	}, execution.PricePath{Last: d("98")}, decimal.Zero())

	if len(fills) != 3 {
		t.Fatalf("fills = %d, want 3", len(fills))
	}
	if fills[0].ClientOrderID != "far" {
		t.Fatalf("first fill = %s, want far (at market price)", fills[0].ClientOrderID)
	}
	if fills[1].ClientOrderID != "near" || fills[2].ClientOrderID != "partial" {
		t.Fatalf("fill order = %s, %s, want near, partial", fills[1].ClientOrderID, fills[2].ClientOrderID)
	}
	assertDecimal(t, "partial quantity", fills[2].Quantity, d("2"))
}
