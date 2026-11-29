package runtime

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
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
