// Package gridguard holds the shared price-scale and placement rules used by
// plan evaluation, runtime guards, and replay. It performs decimal-only
// arithmetic so every caller compares the same values.
package gridguard

import "github.com/johnson407/trading-bot/engine/internal/decimal"

// OffScaleRatio is the multiple above or below the market at which a center
// price is treated as a unit or decimal-place mistake. Unit mistakes move a
// price by powers of ten, so 10x catches a one-decimal slip while leaving
// genuine drift alone.
const OffScaleRatio = "10"

// OffScale reports the center-to-market ratio (always >= 1) and whether the
// center is at least OffScaleRatio above or below the market. A non-positive
// center or market is not evaluated and returns a zero ratio with false.
func OffScale(center, market decimal.Decimal) (decimal.Decimal, bool) {
	if !center.IsPositive() || !market.IsPositive() {
		return decimal.Zero(), false
	}

	ratio, err := center.Div(market)
	if err != nil {
		return decimal.Zero(), false
	}

	inverse, err := market.Div(center)
	if err != nil {
		return decimal.Zero(), false
	}

	if inverse.GreaterThan(ratio) {
		ratio = inverse
	}

	return ratio, ratio.GreaterThanOrEqual(decimal.MustParse(OffScaleRatio))
}

// Crossed reports whether a limit intent is already marketable at the given
// market price. A non-positive market or limit is not evaluated.
func Crossed(side string, limit, market decimal.Decimal) bool {
	if !market.IsPositive() || !limit.IsPositive() {
		return false
	}

	switch side {
	case "buy":
		return limit.GreaterThanOrEqual(market)
	case "sell":
		return limit.LessThanOrEqual(market)
	default:
		return false
	}
}
