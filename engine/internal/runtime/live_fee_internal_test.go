package runtime

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

func TestLiveFillFeeFallsBackToConfiguredRate(t *testing.T) {
	price := decimal.MustParse("100")
	quantity := decimal.MustParse("1")
	filled := decimal.MustParse("2")
	rate := decimal.MustParse("0.001")
	reported := decimal.MustParse("0.5")

	cases := []struct {
		name     string
		reported *decimal.Decimal
		want     string
	}{
		{name: "prorates reported fee", reported: &reported, want: "0.25"},
		{name: "falls back when absent", reported: nil, want: "0.1"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := liveFillFee(price, quantity, filled, rate, testCase.reported)
			if got.String() != testCase.want {
				t.Fatalf("fee = %s, want %s", got.String(), testCase.want)
			}
		})
	}
}

func TestLiveFillFeeKeepsExplicitZero(t *testing.T) {
	zero := decimal.Zero()
	got := liveFillFee(decimal.MustParse("100"), decimal.MustParse("1"), decimal.MustParse("1"), decimal.MustParse("0.001"), &zero)
	if !got.IsZero() {
		t.Fatalf("fee = %s, want zero", got.String())
	}
}

func TestBuildLiveOrderChangeOnlyChargesQuoteAssetFees(t *testing.T) {
	bot := &Bot{
		Exchange:     "binance",
		Symbol:       "BNB/BTC",
		Base:         decimal.Zero(),
		Quote:        decimal.MustParse("1"),
		AverageEntry: decimal.Zero(),
		Realized:     decimal.Zero(),
		Fees:         decimal.Zero(),
		FeeRate:      decimal.Zero(),
	}

	cases := []struct {
		name         string
		feeCurrency  string
		fee          string
		wantQuote    string
		wantRealized string
	}{
		{name: "quote fee", feeCurrency: "BTC", fee: "0.00008", wantQuote: "0.19992", wantRealized: "-0.00008"},
		{name: "third asset fee", feeCurrency: "BNB", fee: "0.0001", wantQuote: "0.2", wantRealized: "0"},
		{name: "empty fee currency", feeCurrency: "", fee: "0.0001", wantQuote: "0.2", wantRealized: "0"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fee := decimal.MustParse(tc.fee)
			remote := exchange.Order{
				ExchangeOrderID: "1",
				ClientOrderID:   "buy-1",
				Status:          exchange.StatusOpen,
				Side:            exchange.SideBuy,
				Price:           decimal.MustParse("0.008"),
				Quantity:        decimal.MustParse("100"),
				FilledQuantity:  decimal.MustParse("100"),
				AveragePrice:    decimal.MustParse("0.008"),
				Fee:             &fee,
				FeeCurrency:     tc.feeCurrency,
			}

			change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote)
			if change.Err != nil {
				t.Fatalf("BuildLiveOrderChange returned error: %v", change.Err)
			}
			if change.Fill == nil {
				t.Fatal("expected a fill")
			}
			if change.Fill.FeeCurrency != tc.feeCurrency {
				t.Fatalf("fee currency = %q, want %q", change.Fill.FeeCurrency, tc.feeCurrency)
			}
			if !change.Fill.Quote.Equals(decimal.MustParse(tc.wantQuote)) {
				t.Fatalf("quote = %s, want %s", change.Fill.Quote, tc.wantQuote)
			}
			if !change.Fill.RealizedPnL.Equals(decimal.MustParse(tc.wantRealized)) {
				t.Fatalf("realized pnl = %s, want %s", change.Fill.RealizedPnL, tc.wantRealized)
			}
		})
	}
}
