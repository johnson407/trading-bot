package backtest

import (
	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

// BacktestRiskGuard applies the shared execution admission rules to replay.
type BacktestRiskGuard struct {
	limits  RiskLimits
	feeRate decimal.Decimal
}

// NewBacktestRiskGuard creates the replay risk guard.
func NewBacktestRiskGuard(limits RiskLimits, feeRate decimal.Decimal) *BacktestRiskGuard {
	return &BacktestRiskGuard{limits: limits, feeRate: feeRate}
}

// CheckOrder applies the same admission rules as paper and live trading. The
// replay-only sell-inventory guard stays here because it depends on orders
// resting in the simulated book.
func (g *BacktestRiskGuard) CheckOrder(
	side strategy.Side,
	price decimal.Decimal,
	quantity decimal.Decimal,
	portfolio *InMemoryPortfolio,
	book *SimulatedOrderBook,
) (bool, string) {
	if !price.IsPositive() || !quantity.IsPositive() {
		return false, execution.ReasonInvalidOrder
	}

	if side == strategy.SideSell {
		reserved := book.ReservedSellQuantity()
		available := portfolio.Base.Sub(reserved)
		if quantity.GreaterThan(available) {
			return false, "risk.insufficient_inventory"
		}
	}

	openBuyNotional := book.OpenBuyNotional()

	verdict := execution.Admit(
		execution.Candidate{
			Side:     execution.Side(side),
			Price:    price,
			Quantity: quantity,
		},
		execution.AdmissionState{
			FreeQuote:       portfolio.Quote,
			BaseInventory:   portfolio.Base,
			OpenBuyNotional: openBuyNotional,
			OpenBuyFee:      openBuyNotional.Mul(g.feeRate),
			OpenOrderCount:  book.OpenCount(),
		},
		execution.AdmissionLimits{
			FeeRate:             g.feeRate,
			MaxPositionNotional: g.limits.MaxPositionNotional,
			MaxOpenOrders:       g.limits.MaxOpenOrders,
		},
	)
	if !verdict.Allowed {
		return false, verdict.Reason
	}

	return true, ""
}
