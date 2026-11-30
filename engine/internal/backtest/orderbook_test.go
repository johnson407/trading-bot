package backtest

import (
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func TestOrderBookReleasesClosedOrders(t *testing.T) {
	book := NewSimulatedOrderBook("USDT")
	at := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	first := book.Place(strategy.SideBuy, decimal.MustParse("99"), decimal.MustParse("1"), nil, 0)
	second := book.Place(strategy.SideBuy, decimal.MustParse("98"), decimal.MustParse("1"), nil, 0)

	if first.ClientOrderID != "backtest-1" || second.ClientOrderID != "backtest-2" {
		t.Fatalf("unexpected order ids: %q, %q", first.ClientOrderID, second.ClientOrderID)
	}

	if canceled := book.Cancel(first.ClientOrderID); canceled != first {
		t.Fatalf("cancel returned %v, want the placed order", canceled)
	}
	if book.OpenCount() != 1 {
		t.Fatalf("open count after cancel = %d, want 1", book.OpenCount())
	}
	if _, retained := book.openByID[first.ClientOrderID]; retained {
		t.Fatalf("canceled order %q is still retained", first.ClientOrderID)
	}

	fill := book.Fill(second, at, decimal.MustParse("98"), decimal.Zero())
	if fill.Sequence != 1 {
		t.Fatalf("fill sequence = %d, want 1", fill.Sequence)
	}
	if book.OpenCount() != 0 {
		t.Fatalf("open count after fill = %d, want 0", book.OpenCount())
	}
	if _, retained := book.openByID[second.ClientOrderID]; retained {
		t.Fatalf("filled order %q is still retained", second.ClientOrderID)
	}

	third := book.Place(strategy.SideSell, decimal.MustParse("101"), decimal.MustParse("1"), nil, 1)
	if third.ClientOrderID != "backtest-3" {
		t.Fatalf("next order id = %q, want backtest-3", third.ClientOrderID)
	}
	if len(book.open) != 1 || book.open[0] != third {
		t.Fatalf("open orders = %v, want only the newly placed order", book.open)
	}
}
