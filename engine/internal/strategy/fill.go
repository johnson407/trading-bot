package strategy

import (
	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

// ExecutionFillEvent adapts a shared execution fill to the strategy lifecycle
// event. ExchangeFillID and OrderPrice are venue/bookkeeping details that the
// execution kernel deliberately does not carry.
func ExecutionFillEvent(fill execution.Fill, exchangeFillID string, orderPrice decimal.Decimal) FillEvent {
	var clientOrderID *string
	if fill.ClientOrderID != "" {
		clientOrderID = &fill.ClientOrderID
	}

	return FillEvent{
		ExchangeFillID:    exchangeFillID,
		Side:              Side(fill.Side),
		Price:             fill.Price,
		OrderPrice:        orderPrice,
		Quantity:          fill.Quantity,
		Fee:               fill.Fee,
		ClientOrderID:     clientOrderID,
		GridLevelSequence: fill.LevelSequence,
	}
}
