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

func liveFeeBot() *Bot {
	return &Bot{
		Exchange:     "binance",
		Symbol:       "BTC/USDT",
		Base:         decimal.Zero(),
		Quote:        decimal.MustParse("1000"),
		AverageEntry: decimal.Zero(),
		Realized:     decimal.Zero(),
		Fees:         decimal.Zero(),
		FeeRate:      decimal.Zero(),
	}
}

func TestBuildLiveOrderChangeClassifiesFeeAssets(t *testing.T) {
	cases := []struct {
		name         string
		feeCurrency  string
		fee          string
		wantBase     string
		wantQuote    string
		wantRealized string
		wantFees     string
	}{
		{
			name:         "base asset fee",
			feeCurrency:  "BTC",
			fee:          "0.0000002",
			wantBase:     "0.0001998",
			wantQuote:    "990.591588",
			wantRealized: "-0.009408412",
			wantFees:     "0.009408412",
		},
		{
			name:         "quote asset fee",
			feeCurrency:  "USDT",
			fee:          "0.01",
			wantBase:     "0.0002",
			wantQuote:    "990.581588",
			wantRealized: "-0.01",
			wantFees:     "0.01",
		},
		{
			name:         "third asset fee",
			feeCurrency:  "BNB",
			fee:          "0.01",
			wantBase:     "0.0002",
			wantQuote:    "990.591588",
			wantRealized: "0",
			wantFees:     "0",
		},
		{
			name:         "empty fee currency is record only",
			feeCurrency:  "",
			fee:          "0.01",
			wantBase:     "0.0002",
			wantQuote:    "990.591588",
			wantRealized: "0",
			wantFees:     "0",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fee := decimal.MustParse(tc.fee)
			bot := liveFeeBot()
			remote := exchange.Order{
				ExchangeOrderID: "1",
				ClientOrderID:   "buy-1",
				Status:          exchange.StatusFilled,
				Side:            exchange.SideBuy,
				Price:           decimal.MustParse("47042.06"),
				Quantity:        decimal.MustParse("0.0002"),
				FilledQuantity:  decimal.MustParse("0.0002"),
				AveragePrice:    decimal.MustParse("47042.06"),
			}
			trades := []exchange.Trade{{
				TradeID:     "101",
				OrderID:     "1",
				Side:        exchange.SideBuy,
				Price:       decimal.MustParse("47042.06"),
				Quantity:    decimal.MustParse("0.0002"),
				Fee:         &fee,
				FeeCurrency: tc.feeCurrency,
			}}

			change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote, trades)
			if change.Err != nil {
				t.Fatalf("BuildLiveOrderChange returned error: %v", change.Err)
			}
			if len(change.Fills) != 1 {
				t.Fatalf("fills = %d, want 1", len(change.Fills))
			}
			fill := change.Fills[0]
			if fill.FeeCurrency != tc.feeCurrency {
				t.Fatalf("fee currency = %q, want %q", fill.FeeCurrency, tc.feeCurrency)
			}
			if !fill.Base.Equals(decimal.MustParse(tc.wantBase)) {
				t.Fatalf("base = %s, want %s", fill.Base, tc.wantBase)
			}
			if !fill.Quote.Equals(decimal.MustParse(tc.wantQuote)) {
				t.Fatalf("quote = %s, want %s", fill.Quote, tc.wantQuote)
			}
			if !fill.RealizedPnL.Equals(decimal.MustParse(tc.wantRealized)) {
				t.Fatalf("realized pnl = %s, want %s", fill.RealizedPnL, tc.wantRealized)
			}
			if !fill.Fees.Equals(decimal.MustParse(tc.wantFees)) {
				t.Fatalf("fees = %s, want %s", fill.Fees, tc.wantFees)
			}
			if fill.ExchangeID != "buy-1-trade-101" {
				t.Fatalf("exchange fill id = %q, want buy-1-trade-101", fill.ExchangeID)
			}
		})
	}
}

func TestBuildLiveOrderChangeRequiresTradesForNewFilledQuantity(t *testing.T) {
	bot := liveFeeBot()
	remote := exchange.Order{
		ClientOrderID:  "buy-1",
		Status:         exchange.StatusFilled,
		Side:           exchange.SideBuy,
		Price:          decimal.MustParse("100"),
		Quantity:       decimal.MustParse("1"),
		FilledQuantity: decimal.MustParse("1"),
		AveragePrice:   decimal.MustParse("100"),
	}

	change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote, nil)
	if change.Err == nil {
		t.Fatal("expected an error when a positive newly filled quantity has no venue trades")
	}
	if len(change.Fills) != 0 {
		t.Fatalf("fills = %d, want 0", len(change.Fills))
	}
}

func TestBuildLiveOrderChangeUsesConfiguredRateOnlyWhenTradeOmitsFee(t *testing.T) {
	bot := liveFeeBot()
	bot.FeeRate = decimal.MustParse("0.001")
	remote := exchange.Order{
		ClientOrderID:  "buy-1",
		Status:         exchange.StatusFilled,
		Side:           exchange.SideBuy,
		Price:          decimal.MustParse("100"),
		Quantity:       decimal.MustParse("1"),
		FilledQuantity: decimal.MustParse("1"),
		AveragePrice:   decimal.MustParse("100"),
	}
	trades := []exchange.Trade{{
		TradeID:     "7",
		Side:        exchange.SideBuy,
		Price:       decimal.MustParse("100"),
		Quantity:    decimal.MustParse("1"),
		Fee:         nil,
		FeeCurrency: "",
	}}

	change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote, trades)
	if change.Err != nil {
		t.Fatalf("BuildLiveOrderChange returned error: %v", change.Err)
	}
	if len(change.Fills) != 1 {
		t.Fatalf("fills = %d, want 1", len(change.Fills))
	}
	fill := change.Fills[0]
	if !fill.Fee.Equals(decimal.MustParse("0.1")) || fill.FeeCurrency != "USDT" {
		t.Fatalf("fee = %s %q, want 0.1 USDT", fill.Fee, fill.FeeCurrency)
	}
	if !fill.Quote.Equals(decimal.MustParse("899.9")) {
		t.Fatalf("quote = %s, want 899.9", fill.Quote)
	}
}

func TestBuildLiveOrderChangeKeepsExplicitZeroAndCreditsRebate(t *testing.T) {
	cases := []struct {
		name         string
		fee          string
		wantQuote    string
		wantRealized string
		wantFees     string
	}{
		{name: "explicit zero", fee: "0", wantQuote: "900", wantRealized: "0", wantFees: "0"},
		{name: "negative rebate", fee: "-0.01", wantQuote: "900.01", wantRealized: "0.01", wantFees: "-0.01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bot := liveFeeBot()
			bot.FeeRate = decimal.MustParse("0.001")
			fee := decimal.MustParse(tc.fee)
			remote := exchange.Order{
				ClientOrderID: "buy-1", Status: exchange.StatusFilled, Side: exchange.SideBuy,
				Price: decimal.MustParse("100"), Quantity: decimal.MustParse("1"),
				FilledQuantity: decimal.MustParse("1"), AveragePrice: decimal.MustParse("100"),
			}
			trades := []exchange.Trade{{
				TradeID: "1", Side: exchange.SideBuy, Price: decimal.MustParse("100"),
				Quantity: decimal.MustParse("1"), Fee: &fee, FeeCurrency: "USDT",
			}}
			change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote, trades)
			if change.Err != nil {
				t.Fatalf("BuildLiveOrderChange returned error: %v", change.Err)
			}
			fill := change.Fills[0]
			if !fill.Quote.Equals(decimal.MustParse(tc.wantQuote)) {
				t.Fatalf("quote = %s, want %s", fill.Quote, tc.wantQuote)
			}
			if !fill.RealizedPnL.Equals(decimal.MustParse(tc.wantRealized)) {
				t.Fatalf("realized = %s, want %s", fill.RealizedPnL, tc.wantRealized)
			}
			if !fill.Fees.Equals(decimal.MustParse(tc.wantFees)) {
				t.Fatalf("fees = %s, want %s", fill.Fees, tc.wantFees)
			}
		})
	}
}

func TestBuildLiveOrderChangeAppliesEachTradeOnceWithItsOwnFee(t *testing.T) {
	bot := liveFeeBot()
	remote := exchange.Order{
		ClientOrderID:  "buy-1",
		Status:         exchange.StatusFilled,
		Side:           exchange.SideBuy,
		Price:          decimal.MustParse("100"),
		Quantity:       decimal.MustParse("2"),
		FilledQuantity: decimal.MustParse("2"),
		AveragePrice:   decimal.MustParse("100"),
	}
	feeOne := decimal.MustParse("0.001")
	feeTwo := decimal.MustParse("0.002")
	trades := []exchange.Trade{
		{TradeID: "1", Side: exchange.SideBuy, Price: decimal.MustParse("100"), Quantity: decimal.MustParse("1"), Fee: &feeOne, FeeCurrency: "BTC"},
		{TradeID: "2", Side: exchange.SideBuy, Price: decimal.MustParse("100"), Quantity: decimal.MustParse("1"), Fee: &feeTwo, FeeCurrency: "BTC"},
	}

	change := BuildLiveOrderChange(bot, 1, decimal.Zero(), remote, trades)
	if change.Err != nil {
		t.Fatalf("BuildLiveOrderChange returned error: %v", change.Err)
	}
	if len(change.Fills) != 2 {
		t.Fatalf("fills = %d, want 2", len(change.Fills))
	}
	if change.Fills[0].ExchangeID != "buy-1-trade-1" || change.Fills[1].ExchangeID != "buy-1-trade-2" {
		t.Fatalf("exchange ids = %q/%q", change.Fills[0].ExchangeID, change.Fills[1].ExchangeID)
	}
	if !change.Fills[0].Base.Equals(decimal.MustParse("0.999")) || !change.Fills[1].Base.Equals(decimal.MustParse("1.997")) {
		t.Fatalf("bases = %s/%s, want 0.999/1.997", change.Fills[0].Base, change.Fills[1].Base)
	}
	if !change.Fills[1].RealizedPnL.Equals(decimal.MustParse("-0.3")) || !change.Fills[1].Fees.Equals(decimal.MustParse("0.3")) {
		t.Fatalf("realized/fees = %s/%s, want -0.3/0.3", change.Fills[1].RealizedPnL, change.Fills[1].Fees)
	}
}

func TestBuildLiveOrderChangeRejectsInvalidAndDuplicateTrades(t *testing.T) {
	baseRemote := exchange.Order{
		ExchangeOrderID: "ex-1",
		ClientOrderID:   "buy-1",
		Status:          exchange.StatusFilled,
		Side:            exchange.SideBuy,
		Price:           decimal.MustParse("100"),
		Quantity:        decimal.MustParse("2"),
		FilledQuantity:  decimal.MustParse("2"),
		AveragePrice:    decimal.MustParse("100"),
	}
	valid := func() exchange.Trade {
		return exchange.Trade{
			TradeID: "1", OrderID: "ex-1", Side: exchange.SideBuy,
			Price: decimal.MustParse("100"), Quantity: decimal.MustParse("1"),
		}
	}
	cases := []struct {
		name   string
		remote exchange.Order
		trades []exchange.Trade
	}{
		{
			name:   "duplicate trade id",
			remote: baseRemote,
			trades: func() []exchange.Trade {
				one, two := valid(), valid()
				two.Quantity = decimal.MustParse("1")
				return []exchange.Trade{one, two}
			}(),
		},
		{
			name:   "missing trade id",
			remote: baseRemote,
			trades: func() []exchange.Trade {
				trade := valid()
				trade.TradeID = ""
				return []exchange.Trade{trade}
			}(),
		},
		{
			name:   "non-positive quantity",
			remote: baseRemote,
			trades: func() []exchange.Trade {
				trade := valid()
				trade.Quantity = decimal.Zero()
				return []exchange.Trade{trade}
			}(),
		},
		{
			name:   "trade side conflicts with order",
			remote: baseRemote,
			trades: func() []exchange.Trade {
				trade := valid()
				trade.Side = exchange.SideSell
				return []exchange.Trade{trade}
			}(),
		},
		{
			name:   "trade belongs to another order",
			remote: baseRemote,
			trades: func() []exchange.Trade {
				trade := valid()
				trade.OrderID = "other"
				return []exchange.Trade{trade}
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			change := BuildLiveOrderChange(liveFeeBot(), 1, decimal.Zero(), tc.remote, tc.trades)
			if change.Err == nil {
				t.Fatalf("expected an error, got fills %d", len(change.Fills))
			}
			if len(change.Fills) != 0 {
				t.Fatalf("fills = %d, want none", len(change.Fills))
			}
		})
	}
}
