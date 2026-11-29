package execution

import (
	"sort"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

// PricePath is the observed market price used by Match. A paper tick and a
// replay candle both supply their close; a different price source only needs
// to construct a different path.
type PricePath struct {
	Last decimal.Decimal
}

// Match fills every crossed order at the better of its limit and the observed
// price, for the full remaining quantity. Orders closest to the observed price
// fill first; an equal distance is broken by the lower price.
func Match(orders []Order, path PricePath, feeRate decimal.Decimal) []Fill {
	last := zeroOrValue(path.Last)
	rate := zeroOrValue(feeRate)

	type candidate struct {
		order     Order
		remaining decimal.Decimal
		fillPrice decimal.Decimal
		distance  decimal.Decimal
	}

	candidates := make([]candidate, 0, len(orders))
	for _, order := range orders {
		order.Price = zeroOrValue(order.Price)
		order.Quantity = zeroOrValue(order.Quantity)
		order.FilledQuantity = zeroOrValue(order.FilledQuantity)

		remaining := order.Remaining()
		if !remaining.IsPositive() {
			continue
		}

		crossed := last.GreaterThanOrEqual(order.Price)
		if order.Side == SideBuy {
			crossed = last.LessThanOrEqual(order.Price)
		}
		if !crossed {
			continue
		}

		fillPrice := order.Price
		if order.Side == SideBuy && last.LessThan(fillPrice) {
			fillPrice = last
		}
		if order.Side == SideSell && last.GreaterThan(fillPrice) {
			fillPrice = last
		}

		candidates = append(candidates, candidate{
			order:     order,
			remaining: remaining,
			fillPrice: fillPrice,
			distance:  order.Price.Sub(last).Abs(),
		})
	}

	sort.SliceStable(candidates, func(left, right int) bool {
		if comparison := candidates[left].distance.Compare(candidates[right].distance); comparison != 0 {
			return comparison < 0
		}

		return candidates[left].order.Price.LessThan(candidates[right].order.Price)
	})

	fills := make([]Fill, 0, len(candidates))
	for _, entry := range candidates {
		fee := entry.fillPrice.Mul(entry.remaining).Mul(rate)
		fills = append(fills, Fill{
			ClientOrderID: entry.order.ClientOrderID,
			Side:          entry.order.Side,
			Price:         entry.fillPrice,
			Quantity:      entry.remaining,
			Fee:           fee,
			QuoteFee:      fee,
			LevelSequence: entry.order.LevelSequence,
		})
	}

	return fills
}
