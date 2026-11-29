package backtest

import (
	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

// InMemoryPortfolio is the shared execution portfolio used by replay.
type InMemoryPortfolio = execution.Portfolio

// NewInMemoryPortfolio starts with the configured quote capital.
func NewInMemoryPortfolio(capital decimal.Decimal) *InMemoryPortfolio {
	return &execution.Portfolio{
		Base:         decimal.Zero(),
		Quote:        capital,
		AverageEntry: decimal.Zero(),
		RealizedPnL:  decimal.Zero(),
		Fees:         decimal.Zero(),
	}
}
