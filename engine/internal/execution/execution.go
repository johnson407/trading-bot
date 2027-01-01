// Package execution implements the trading semantics shared by the paper
// runtime, live runtime, and backtest replay: order admission, risk actions,
// fill matching, grid reconciliation, and portfolio accounting. It depends
// only on the decimal package so all three execution modes can import it
// without pulling in a database, an exchange, or the scheduler.
package execution

import (
	"fmt"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

// Side is the order side. It stays string-backed so SQL inserts, persisted
// strategy JSON, and golden fixtures keep their current representation.
type Side string

const (
	SideBuy  Side = "buy"
	SideSell Side = "sell"
)

// Order is an open limit order as seen by the execution kernel.
type Order struct {
	ClientOrderID  string
	Side           Side
	Price          decimal.Decimal
	Quantity       decimal.Decimal
	FilledQuantity decimal.Decimal
	LevelSequence  *int
}

// Remaining returns the quantity still open on the order.
func (o Order) Remaining() decimal.Decimal {
	return o.Quantity.Sub(o.FilledQuantity)
}

// Fill is a completed execution. Fee is the venue-reported fee; QuoteFee and
// BaseFee are the quote- and base-asset fee amounts applied to portfolio
// accounting. Paper and replay set QuoteFee equal to Fee. A fee in a third
// asset is recorded on Fee/FeeCurrency only and leaves both fee fields zero.
type Fill struct {
	ClientOrderID string
	Side          Side
	Price         decimal.Decimal
	Quantity      decimal.Decimal
	Fee           decimal.Decimal
	FeeCurrency   string
	QuoteFee      decimal.Decimal
	BaseFee       decimal.Decimal
	LevelSequence *int
}

// Portfolio is the shared inventory and profit-and-loss state.
type Portfolio struct {
	Base         decimal.Decimal
	Quote        decimal.Decimal
	AverageEntry decimal.Decimal
	RealizedPnL  decimal.Decimal
	Fees         decimal.Decimal
}

// Apply updates the portfolio with one fill. Quote fees reduce quote inventory;
// base fees reduce base inventory and are reflected in realized P&L using
// fill-price value on buys and average-entry cost on sells. Fees paid records
// the quote-equivalent fee at fill price.
func (p *Portfolio) Apply(fill Fill) error {
	p.Base = zeroOrValue(p.Base)
	p.Quote = zeroOrValue(p.Quote)
	p.AverageEntry = zeroOrValue(p.AverageEntry)
	p.RealizedPnL = zeroOrValue(p.RealizedPnL)
	p.Fees = zeroOrValue(p.Fees)

	fill.Price = zeroOrValue(fill.Price)
	fill.Quantity = zeroOrValue(fill.Quantity)
	fill.QuoteFee = zeroOrValue(fill.QuoteFee)
	fill.BaseFee = zeroOrValue(fill.BaseFee)

	notional := fill.Price.Mul(fill.Quantity)
	baseFeeValue := fill.BaseFee.Mul(fill.Price)

	switch fill.Side {
	case SideBuy:
		receivedBase := fill.Quantity.Sub(fill.BaseFee)
		if !receivedBase.IsPositive() {
			return fmt.Errorf("cannot apply buy of %s base units with a %s base fee", fill.Quantity.String(), fill.BaseFee.String())
		}
		newBase := p.Base.Add(receivedBase)
		if newBase.IsNegative() {
			return fmt.Errorf("cannot apply buy: resulting base inventory would be negative")
		}
		if newBase.IsPositive() {
			average, err := p.Base.Mul(p.AverageEntry).Add(fill.Price.Mul(receivedBase)).Div(newBase)
			if err != nil {
				return err
			}
			p.AverageEntry = average
		}
		p.Base = newBase
		p.Quote = p.Quote.Sub(notional).Sub(fill.QuoteFee)
		p.RealizedPnL = p.RealizedPnL.Sub(fill.QuoteFee).Sub(baseFeeValue)
	case SideSell:
		disposal := fill.Quantity.Add(fill.BaseFee)
		if disposal.GreaterThan(p.Base) {
			return fmt.Errorf("cannot sell %s base units plus %s base fee; only %s available", fill.Quantity.String(), fill.BaseFee.String(), p.Base.String())
		}
		p.RealizedPnL = p.RealizedPnL.Add(fill.Price.Sub(p.AverageEntry).Mul(fill.Quantity)).Sub(fill.QuoteFee).Sub(p.AverageEntry.Mul(fill.BaseFee))
		p.Base = p.Base.Sub(disposal)
		p.Quote = p.Quote.Add(notional).Sub(fill.QuoteFee)
		if p.Base.IsZero() {
			p.AverageEntry = decimal.Zero()
		}
	default:
		return ErrInvalidSide
	}

	p.Fees = p.Fees.Add(fill.QuoteFee).Add(baseFeeValue)

	return nil
}

// Equity returns quote inventory plus base inventory marked at mark.
func (p Portfolio) Equity(mark decimal.Decimal) decimal.Decimal {
	return zeroOrValue(p.Quote).Add(zeroOrValue(p.Base).Mul(zeroOrValue(mark)))
}

// Unrealized returns the open-position profit and loss at mark. A flat or
// short position has no unrealized profit in the current model.
func (p Portfolio) Unrealized(mark decimal.Decimal) decimal.Decimal {
	if !p.Base.IsPositive() || !p.AverageEntry.IsPositive() {
		return decimal.Zero()
	}

	return mark.Sub(p.AverageEntry).Mul(p.Base)
}

// zeroOrValue turns the nil coefficient of a zero-value Decimal into the
// initialized zero so arithmetic on a struct literal does not panic.
func zeroOrValue(value decimal.Decimal) decimal.Decimal {
	if value.IsZero() {
		return decimal.Zero()
	}

	return value
}
