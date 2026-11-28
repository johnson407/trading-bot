package execution

import "github.com/johnson407/trading-bot/engine/internal/decimal"

// Admission reasons are stable values used by logs, tests, and risk events.
const (
	ReasonInvalidOrder        = "risk.invalid_order"
	ReasonInsufficientCapital = "risk.insufficient_capital"
	ReasonPositionLimit       = "risk.position_limit"
	ReasonOpenOrderLimit      = "risk.open_order_limit"
)

// Candidate is an order awaiting admission.
type Candidate struct {
	Side     Side
	Price    decimal.Decimal
	Quantity decimal.Decimal
}

// AdmissionState is the inventory and open-order state used by Admit.
type AdmissionState struct {
	FreeQuote       decimal.Decimal
	BaseInventory   decimal.Decimal
	OpenBuyNotional decimal.Decimal
	OpenBuyFee      decimal.Decimal
	OpenOrderCount  int
}

// AdmissionLimits are the configured risk limits.
type AdmissionLimits struct {
	FeeRate             decimal.Decimal
	MaxPositionNotional decimal.Decimal
	MaxOpenOrders       int
}

// Verdict is the admission decision.
type Verdict struct {
	Allowed           bool
	Reason            string
	ProjectedNotional decimal.Decimal
}

// Admit applies capital, position-notional, and open-order limits. It never
// pauses a bot, cancels an order, or talks to an exchange.
func Admit(candidate Candidate, state AdmissionState, limits AdmissionLimits) Verdict {
	candidate.Price = zeroOrValue(candidate.Price)
	candidate.Quantity = zeroOrValue(candidate.Quantity)
	state.FreeQuote = zeroOrValue(state.FreeQuote)
	state.BaseInventory = zeroOrValue(state.BaseInventory)
	state.OpenBuyNotional = zeroOrValue(state.OpenBuyNotional)
	state.OpenBuyFee = zeroOrValue(state.OpenBuyFee)
	limits.FeeRate = zeroOrValue(limits.FeeRate)
	limits.MaxPositionNotional = zeroOrValue(limits.MaxPositionNotional)

	if !candidate.Price.IsPositive() || !candidate.Quantity.IsPositive() {
		return Verdict{Reason: ReasonInvalidOrder}
	}
	if candidate.Side != SideBuy && candidate.Side != SideSell {
		return Verdict{Reason: ReasonInvalidOrder}
	}

	notional := candidate.Price.Mul(candidate.Quantity)
	fee := notional.Mul(limits.FeeRate)
	openBuyNotional := zeroOrValue(state.OpenBuyNotional)
	openBuyFee := zeroOrValue(state.OpenBuyFee)

	if candidate.Side == SideBuy {
		committed := openBuyNotional.Add(openBuyFee).Add(notional).Add(fee)
		if committed.GreaterThan(state.FreeQuote) {
			return Verdict{Reason: ReasonInsufficientCapital}
		}
	}

	// The open-order cap was checked before the position limit in both
	// original paths; keep that order so skip counters and events match.
	if state.OpenOrderCount+1 > limits.MaxOpenOrders {
		return Verdict{Reason: ReasonOpenOrderLimit}
	}

	projected := zeroOrValue(state.BaseInventory).Abs().Mul(candidate.Price).Add(openBuyNotional)
	if candidate.Side == SideBuy {
		projected = projected.Add(notional)
	} else {
		projected = projected.Sub(notional)
		if projected.IsNegative() {
			projected = decimal.Zero()
		}
	}
	if projected.GreaterThan(limits.MaxPositionNotional) {
		return Verdict{Reason: ReasonPositionLimit, ProjectedNotional: projected}
	}

	return Verdict{Allowed: true, ProjectedNotional: projected}
}
