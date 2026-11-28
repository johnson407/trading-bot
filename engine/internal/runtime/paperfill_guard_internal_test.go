package runtime

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func TestPaperFillAllowedPreservesInventoryGuards(t *testing.T) {
	bot := &Bot{Base: mustDecimal("1"), Quote: mustDecimal("100")}

	if !paperFillAllowed(bot, execution.Fill{Side: execution.SideBuy, Price: mustDecimal("50"), Quantity: mustDecimal("1"), Fee: mustDecimal("1")}) {
		t.Fatal("buy within quote inventory including fee should fill")
	}
	if paperFillAllowed(bot, execution.Fill{Side: execution.SideBuy, Price: mustDecimal("100"), Quantity: mustDecimal("1"), Fee: mustDecimal("1")}) {
		t.Fatal("buy exceeding quote inventory including fee must be skipped")
	}
	if !paperFillAllowed(bot, execution.Fill{Side: execution.SideSell, Price: mustDecimal("50"), Quantity: mustDecimal("1")}) {
		t.Fatal("sell within base inventory should fill")
	}
	if paperFillAllowed(bot, execution.Fill{Side: execution.SideSell, Price: mustDecimal("50"), Quantity: mustDecimal("2")}) {
		t.Fatal("sell exceeding base inventory must be skipped")
	}
	if paperFillAllowed(bot, execution.Fill{Side: execution.Side("hold"), Price: decimal.FromInt(1), Quantity: decimal.FromInt(1)}) {
		t.Fatal("unknown side must be skipped")
	}
}
