package backtest

import (
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

// SimulatedOrder mirrors App\Domain\Backtest\ValueObjects\SimulatedOrder.
type SimulatedOrder struct {
	ClientOrderID     string
	Side              strategy.Side
	Price             decimal.Decimal
	Quantity          decimal.Decimal
	GridLevelSequence *int
	PlacedCandleIndex int
	FilledQuantity    decimal.Decimal
	Status            string
}

// Order status values used by the simulated book.
const (
	OrderOpen     = "open"
	OrderFilled   = "filled"
	OrderCanceled = "canceled"
)

// Remaining mirrors SimulatedOrder::remaining.
func (o *SimulatedOrder) Remaining() decimal.Decimal {
	return o.Quantity.Sub(o.FilledQuantity)
}

// IsOpen mirrors SimulatedOrder::isOpen.
func (o *SimulatedOrder) IsOpen() bool {
	return o.Status == OrderOpen
}

// IsEligible mirrors SimulatedOrder::isEligible.
func (o *SimulatedOrder) IsEligible(candleIndex int) bool {
	return o.IsOpen() && o.PlacedCandleIndex < candleIndex
}

// SimulatedOrderBook mirrors App\Domain\Backtest\Engine\SimulatedOrderBook.
type SimulatedOrderBook struct {
	orders           []*SimulatedOrder
	byID             map[string]*SimulatedOrder
	open             []*SimulatedOrder
	openByID         map[string]*SimulatedOrder
	nextOrderID      int
	nextFillSequence int
	quoteCurrency    string
}

// NewSimulatedOrderBook creates an empty book for the quote asset.
func NewSimulatedOrderBook(quoteCurrency string) *SimulatedOrderBook {
	return &SimulatedOrderBook{
		byID:             map[string]*SimulatedOrder{},
		openByID:         map[string]*SimulatedOrder{},
		nextOrderID:      1,
		nextFillSequence: 1,
		quoteCurrency:    quoteCurrency,
	}
}

// Place adds an open simulated order.
func (b *SimulatedOrderBook) Place(side strategy.Side, price, quantity decimal.Decimal, gridLevelSequence *int, candleIndex int) *SimulatedOrder {
	order := &SimulatedOrder{
		ClientOrderID:     "backtest-" + itoa(b.nextOrderID),
		Side:              side,
		Price:             price,
		Quantity:          quantity,
		GridLevelSequence: gridLevelSequence,
		PlacedCandleIndex: candleIndex,
		FilledQuantity:    decimal.Zero(),
		Status:            OrderOpen,
	}
	b.nextOrderID++
	b.orders = append(b.orders, order)
	b.byID[order.ClientOrderID] = order
	b.open = append(b.open, order)
	b.openByID[order.ClientOrderID] = order

	return order
}

// OpenOrders returns open orders in insertion order.
func (b *SimulatedOrderBook) OpenOrders() []*SimulatedOrder {
	return append([]*SimulatedOrder(nil), b.open...)
}

// OpenOrdersBefore returns open orders placed on an earlier candle.
func (b *SimulatedOrderBook) OpenOrdersBefore(candleIndex int) []*SimulatedOrder {
	eligible := make([]*SimulatedOrder, 0, len(b.open))
	for _, order := range b.open {
		if order.IsEligible(candleIndex) {
			eligible = append(eligible, order)
		}
	}

	return eligible
}

// Matches returns the crossed orders nearest to the close first, using the
// shared matcher. The returned fills are not yet applied to the book.
func (b *SimulatedOrderBook) Matches(close decimal.Decimal, candleIndex int, feeRate decimal.Decimal) []execution.Fill {
	eligible := b.OpenOrdersBefore(candleIndex)
	orders := make([]execution.Order, 0, len(eligible))
	for _, order := range eligible {
		orders = append(orders, execution.Order{
			ClientOrderID:  order.ClientOrderID,
			Side:           execution.Side(order.Side),
			Price:          order.Price,
			Quantity:       order.Quantity,
			FilledQuantity: order.FilledQuantity,
			LevelSequence:  order.GridLevelSequence,
		})
	}

	return execution.Match(orders, execution.PricePath{Last: close}, feeRate)
}

// ApplyMatch marks an order filled from a shared-matcher result.
func (b *SimulatedOrderBook) ApplyMatch(order *SimulatedOrder, match execution.Fill, filledAt time.Time) Fill {
	order.FilledQuantity = order.Quantity
	order.Status = OrderFilled
	b.removeOpen(order.ClientOrderID)

	result := Fill{
		Sequence:          b.nextFillSequence,
		Side:              strategy.Side(match.Side),
		Price:             match.Price,
		Quantity:          match.Quantity,
		Fee:               match.Fee,
		FeeCurrency:       b.quoteCurrency,
		FilledAt:          filledAt,
		ClientOrderID:     order.ClientOrderID,
		GridLevelSequence: order.GridLevelSequence,
	}
	b.nextFillSequence++

	return result
}

// Fill fills the order's remaining quantity using the shared matcher. The
// fill price is the better of the order's limit and the candle close, so a
// market that gaps through a limit does not fill at a stale price.
func (b *SimulatedOrderBook) Fill(order *SimulatedOrder, filledAt time.Time, market, feeRate decimal.Decimal) Fill {
	matched := execution.Match(
		[]execution.Order{{
			ClientOrderID:  order.ClientOrderID,
			Side:           execution.Side(order.Side),
			Price:          order.Price,
			Quantity:       order.Quantity,
			FilledQuantity: order.FilledQuantity,
			LevelSequence:  order.GridLevelSequence,
		}},
		execution.PricePath{Last: market},
		feeRate,
	)
	if len(matched) == 0 {
		return Fill{}
	}

	return b.ApplyMatch(order, matched[0], filledAt)
}

// Cancel cancels an open order by client order id.
func (b *SimulatedOrderBook) Cancel(clientOrderID string) *SimulatedOrder {
	order, ok := b.byID[clientOrderID]
	if !ok || !order.IsOpen() {
		return nil
	}
	order.Status = OrderCanceled
	b.removeOpen(order.ClientOrderID)

	return order
}

// CancelAll cancels every open order in insertion order.
func (b *SimulatedOrderBook) CancelAll() []*SimulatedOrder {
	canceled := b.OpenOrders()
	for _, order := range canceled {
		order.Status = OrderCanceled
		b.removeOpen(order.ClientOrderID)
	}

	return canceled
}

func (b *SimulatedOrderBook) removeOpen(clientOrderID string) {
	if _, ok := b.openByID[clientOrderID]; !ok {
		return
	}
	delete(b.openByID, clientOrderID)
	for index, order := range b.open {
		if order.ClientOrderID == clientOrderID {
			b.open = append(b.open[:index], b.open[index+1:]...)
			return
		}
	}
}

// HasOpenAtPrice reports an open order at the price.
func (b *SimulatedOrderBook) HasOpenAtPrice(price decimal.Decimal) bool {
	for _, order := range b.OpenOrders() {
		if order.Price.Equals(price) {
			return true
		}
	}

	return false
}

// OpenForSequence returns the open order for a grid sequence.
func (b *SimulatedOrderBook) OpenForSequence(sequence int) *SimulatedOrder {
	for _, order := range b.OpenOrders() {
		if order.GridLevelSequence != nil && *order.GridLevelSequence == sequence {
			return order
		}
	}

	return nil
}

// OpenCount returns the number of open orders.
func (b *SimulatedOrderBook) OpenCount() int {
	return len(b.OpenOrders())
}

// OpenBuyNotional returns the remaining buy notional.
func (b *SimulatedOrderBook) OpenBuyNotional() decimal.Decimal {
	total := decimal.Zero()
	for _, order := range b.OpenOrders() {
		if order.Side == strategy.SideBuy {
			total = total.Add(order.Remaining().Mul(order.Price))
		}
	}

	return total
}

// ReservedSellQuantity returns the remaining sell quantity.
func (b *SimulatedOrderBook) ReservedSellQuantity() decimal.Decimal {
	total := decimal.Zero()
	for _, order := range b.OpenOrders() {
		if order.Side == strategy.SideSell {
			total = total.Add(order.Remaining())
		}
	}

	return total
}

// AllOrders returns every order in insertion order.
func (b *SimulatedOrderBook) AllOrders() []*SimulatedOrder {
	return append([]*SimulatedOrder(nil), b.orders...)
}
