package gridguard_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/gridguard"
)

func TestOffScaleBoundaries(t *testing.T) {
	cases := []struct {
		name      string
		center    string
		market    string
		wantRatio string
		wantOff   bool
		evaluated bool
	}{
		{name: "below threshold", center: "9.99", market: "1", wantRatio: "9.99", wantOff: false, evaluated: true},
		{name: "at threshold", center: "10", market: "1", wantRatio: "10", wantOff: true, evaluated: true},
		{name: "inverse at threshold", center: "1", market: "10", wantRatio: "10", wantOff: true, evaluated: true},
		{name: "equal", center: "1", market: "1", wantRatio: "1", wantOff: false, evaluated: true},
		{name: "zero market", center: "1", market: "0", wantRatio: "0", wantOff: false, evaluated: false},
		{name: "negative market", center: "1", market: "-1", wantRatio: "0", wantOff: false, evaluated: false},
		{name: "zero center", center: "0", market: "1", wantRatio: "0", wantOff: false, evaluated: false},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			ratio, off := gridguard.OffScale(decimal.MustParse(test.center), decimal.MustParse(test.market))

			if off != test.wantOff {
				t.Errorf("off = %v, want %v", off, test.wantOff)
			}
			if ratio.String() != test.wantRatio {
				t.Errorf("ratio = %s, want %s", ratio.String(), test.wantRatio)
			}
		})
	}
}

func TestCrossed(t *testing.T) {
	cases := []struct {
		name   string
		side   string
		limit  string
		market string
		want   bool
	}{
		{name: "buy above market", side: "buy", limit: "101", market: "100", want: true},
		{name: "buy at market", side: "buy", limit: "100", market: "100", want: true},
		{name: "buy below market", side: "buy", limit: "99", market: "100", want: false},
		{name: "sell below market", side: "sell", limit: "99", market: "100", want: true},
		{name: "sell at market", side: "sell", limit: "100", market: "100", want: true},
		{name: "sell above market", side: "sell", limit: "101", market: "100", want: false},
		{name: "no market", side: "buy", limit: "100", market: "0", want: false},
		{name: "unknown side", side: "hold", limit: "100", market: "100", want: false},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := gridguard.Crossed(test.side, decimal.MustParse(test.limit), decimal.MustParse(test.market))
			if got != test.want {
				t.Errorf("Crossed(%s, %s, %s) = %v, want %v", test.side, test.limit, test.market, got, test.want)
			}
		})
	}
}
