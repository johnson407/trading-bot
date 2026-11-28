package execution

import "github.com/johnson407/trading-bot/engine/internal/decimal"

// Level is one desired grid level.
type Level struct {
	Sequence int
	Price    decimal.Decimal
	Side     Side
}

// GridState is the persisted grid and its open orders.
type GridState struct {
	Levels     []Level
	OpenOrders []Order
}

// Change is the grid work a caller must apply.
type Change struct {
	Placements    []Level
	Cancellations []Order
	Replaced      bool
}

// Empty reports whether the grid already matches and no work is needed.
func (c Change) Empty() bool {
	return !c.Replaced && len(c.Placements) == 0 && len(c.Cancellations) == 0
}

// Reconcile compares the current grid with the desired ladder. A matching
// ladder is a no-op. A replacement cancels every open order from the replaced
// grid and places the full desired ladder, including prices shared with the
// old grid.
func Reconcile(current GridState, desired []Level) Change {
	if levelsMatch(current.Levels, desired) {
		return Change{}
	}

	cancellations := append([]Order(nil), current.OpenOrders...)
	placements := append([]Level(nil), desired...)

	return Change{
		Placements:    placements,
		Cancellations: cancellations,
		Replaced:      true,
	}
}

func levelsMatch(left, right []Level) bool {
	if len(left) != len(right) {
		return false
	}

	for index := range left {
		if left[index].Sequence != right[index].Sequence {
			return false
		}
		if left[index].Side != right[index].Side {
			return false
		}
		if !left[index].Price.Equals(right[index].Price) {
			return false
		}
	}

	return true
}
