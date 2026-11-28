package execution

import "github.com/johnson407/trading-bot/engine/internal/decimal"

// RiskAction is the action a risk check asks the caller to take.
type RiskAction string

const (
	RiskNone           RiskAction = "none"
	RiskPause          RiskAction = "pause"
	RiskPauseAndCancel RiskAction = "pause_and_cancel"
)

// RiskLimits are the configured protective limits.
type RiskLimits struct {
	DailyLossLimit decimal.Decimal
	ExitRules      ExitRules
	// SkipDailyLoss evaluates protective exits only.
	SkipDailyLoss bool
}

// RiskState is the profit-and-loss state evaluated by CheckRisk.
type RiskState struct {
	RealizedPnL      decimal.Decimal
	DayStartRealized decimal.Decimal
	MarkPrice        decimal.Decimal
	AverageEntry     decimal.Decimal
	BaseInventory    decimal.Decimal
	// DailyLoss lets a caller supply an aggregate loss it already computed,
	// such as the account-wide loss across every bot. When nil, CheckRisk
	// derives the loss from the fields above.
	DailyLoss *decimal.Decimal
}

// RiskDecision is the result of a risk check.
type RiskDecision struct {
	Action RiskAction
	Reason string
	Signal *ExitSignal
	Loss   decimal.Decimal
}

// CheckRisk evaluates protective exits first, then the daily loss limit. It
// never admits or rejects an order; a breach asks the caller to pause and
// cancel. Replay maps the same decision to its terminal outcome.
func CheckRisk(state RiskState, limits RiskLimits) RiskDecision {
	state.RealizedPnL = zeroOrValue(state.RealizedPnL)
	state.DayStartRealized = zeroOrValue(state.DayStartRealized)
	state.MarkPrice = zeroOrValue(state.MarkPrice)
	state.AverageEntry = zeroOrValue(state.AverageEntry)
	state.BaseInventory = zeroOrValue(state.BaseInventory)
	limits.DailyLossLimit = zeroOrValue(limits.DailyLossLimit)

	if signal := limits.ExitRules.Evaluate(
		state.MarkPrice.String(),
		state.AverageEntry.String(),
		state.BaseInventory.String(),
	); signal != nil {
		return RiskDecision{
			Action: RiskPauseAndCancel,
			Reason: signal.RiskEventType(),
			Signal: signal,
		}
	}

	if limits.SkipDailyLoss {
		return RiskDecision{Action: RiskNone}
	}

	unrealized := (Portfolio{
		Base:         state.BaseInventory,
		AverageEntry: state.AverageEntry,
	}).Unrealized(state.MarkPrice)

	loss := decimal.Zero()
	if state.DailyLoss != nil {
		loss = *state.DailyLoss
	} else {
		pnl := state.RealizedPnL.Sub(state.DayStartRealized).Add(unrealized)
		if pnl.IsNegative() {
			loss = pnl.Abs()
		}
	}

	if loss.GreaterThanOrEqual(limits.DailyLossLimit) {
		return RiskDecision{
			Action: RiskPauseAndCancel,
			Reason: "risk.daily_loss",
			Loss:   loss,
		}
	}

	return RiskDecision{Action: RiskNone, Loss: loss}
}
