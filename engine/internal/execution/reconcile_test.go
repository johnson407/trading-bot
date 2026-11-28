package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func level(sequence int, price string, side execution.Side) execution.Level {
	return execution.Level{Sequence: sequence, Price: d(price), Side: side}
}

func TestReconcileMatchingLadderIsNoOp(t *testing.T) {
	levels := []execution.Level{
		level(1, "90", execution.SideBuy),
		level(2, "110", execution.SideSell),
	}
	change := execution.Reconcile(execution.GridState{
		Levels:     levels,
		OpenOrders: []execution.Order{{ClientOrderID: "open"}},
	}, levels)

	if !change.Empty() {
		t.Fatalf("expected a matching ladder to be a no-op, got %+v", change)
	}
}

func TestReconcileReplacementCancelsAllOpenOrders(t *testing.T) {
	current := execution.GridState{
		Levels: []execution.Level{level(1, "90", execution.SideBuy)},
		OpenOrders: []execution.Order{
			{ClientOrderID: "one"},
			{ClientOrderID: "two"},
		},
	}
	desired := []execution.Level{level(1, "95", execution.SideBuy)}

	change := execution.Reconcile(current, desired)
	if !change.Replaced || len(change.Cancellations) != 2 || len(change.Placements) != 1 {
		t.Fatalf("unexpected replacement change: %+v", change)
	}
	if change.Placements[0].Price.String() != "95" {
		t.Fatalf("placement price = %s", change.Placements[0].Price)
	}
}

func TestReconcileReplacesSharedLevels(t *testing.T) {
	current := execution.GridState{
		Levels: []execution.Level{
			level(1, "90", execution.SideBuy),
			level(2, "110", execution.SideSell),
		},
		OpenOrders: []execution.Order{{ClientOrderID: "shared"}},
	}
	desired := []execution.Level{
		level(1, "90", execution.SideBuy),
		level(2, "105", execution.SideSell),
	}

	change := execution.Reconcile(current, desired)
	if !change.Replaced {
		t.Fatal("expected a replacement")
	}
	if len(change.Cancellations) != 1 {
		t.Fatalf("expected the shared open order to be canceled, got %+v", change.Cancellations)
	}
	if len(change.Placements) != 2 {
		t.Fatalf("expected both levels, including the shared price, to be re-placed; got %+v", change.Placements)
	}
}

func TestReconcileFromEmptyGrid(t *testing.T) {
	desired := []execution.Level{level(1, "100", execution.SideBuy)}
	change := execution.Reconcile(execution.GridState{}, desired)

	if !change.Replaced || len(change.Placements) != 1 || len(change.Cancellations) != 0 {
		t.Fatalf("unexpected initial placement: %+v", change)
	}
}
