package strategy

import (
	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

// ExecutionFillEvent adapts a shared execution fill to the strategy lifecycle
// event. OrderPrice is the filled limit price used for disarm bookkeeping.
func ExecutionFillEvent(fill execution.Fill, orderPrice decimal.Decimal) FillEvent {
	return FillEvent{
		Side:              Side(fill.Side),
		Price:             fill.Price,
		OrderPrice:        orderPrice,
		Quantity:          fill.Quantity,
		Fee:               fill.Fee,
		GridLevelSequence: fill.LevelSequence,
	}
}
