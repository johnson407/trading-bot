package execution

import (
	"strings"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

// ExitRule identifies a protective exit rule.
type ExitRule string

// Protective exit rules.
const (
	ExitStopLoss   ExitRule = "stop_loss"
	ExitTakeProfit ExitRule = "take_profit"
	ExitRange      ExitRule = "range_exit"
)

// Label is the human label used in pause messages.
func (r ExitRule) Label() string {
	switch r {
	case ExitStopLoss:
		return "Stop-loss"
	case ExitTakeProfit:
		return "Take-profit"
	case ExitRange:
		return "Range exit"
	default:
		return string(r)
	}
}

// RiskEventType is the event type recorded when the rule triggers.
func (r ExitRule) RiskEventType() string {
	switch r {
	case ExitStopLoss:
		return "risk.stop_loss_triggered"
	case ExitTakeProfit:
		return "risk.take_profit_triggered"
	case ExitRange:
		return "risk.range_exit_triggered"
	default:
		return "risk.exit_triggered"
	}
}

// ExitSignal describes a triggered protective exit.
type ExitSignal struct {
	Rule              ExitRule
	MarkPrice         string
	Threshold         string
	AverageEntryPrice string
	BaseInventory     string
	Bound             *string
}

// Label is the rule's display label.
func (s *ExitSignal) Label() string {
	return s.Rule.Label()
}

// RiskEventType is the rule's risk event type.
func (s *ExitSignal) RiskEventType() string {
	return s.Rule.RiskEventType()
}

// Context returns the PHP ExitSignal context payload.
func (s *ExitSignal) Context() map[string]any {
	context := map[string]any{
		"rule":                string(s.Rule),
		"observed_price":      s.MarkPrice,
		"threshold":           s.Threshold,
		"average_entry_price": s.AverageEntryPrice,
		"base_inventory":      s.BaseInventory,
	}

	if s.Bound != nil {
		context["bound"] = *s.Bound
	}

	return context
}

// ExitRules ports App\Domain\Exit\ExitRules. Values are trimmed; a blank value
// is treated as not configured.
type ExitRules struct {
	StopLossPercent   *string
	TakeProfitPercent *string
	RangeLow          *string
	RangeHigh         *string
}

// NewExitRules normalizes the four optional rule values.
func NewExitRules(stopLossPercent, takeProfitPercent, rangeLow, rangeHigh *string) ExitRules {
	return ExitRules{
		StopLossPercent:   trimmedOptional(stopLossPercent),
		TakeProfitPercent: trimmedOptional(takeProfitPercent),
		RangeLow:          trimmedOptional(rangeLow),
		RangeHigh:         trimmedOptional(rangeHigh),
	}
}

// Empty reports whether no rule is configured.
func (r ExitRules) Empty() bool {
	return r.StopLossPercent == nil && r.TakeProfitPercent == nil && r.RangeLow == nil && r.RangeHigh == nil
}

// ToArray returns the normalized values.
func (r ExitRules) ToArray() map[string]any {
	return map[string]any{
		"stop_loss_percent":   optionalString(r.StopLossPercent),
		"take_profit_percent": optionalString(r.TakeProfitPercent),
		"range_low":           optionalString(r.RangeLow),
		"range_high":          optionalString(r.RangeHigh),
	}
}

// Evaluate returns the first triggered rule in PHP precedence order:
// stop-loss, take-profit, then the range bound.
func (r ExitRules) Evaluate(markPrice, averageEntryPrice, baseInventory string) *ExitSignal {
	mark := decimal.MustParse(markPrice)
	average := decimal.MustParse(averageEntryPrice)
	base := decimal.MustParse(baseInventory)

	if base.IsPositive() && average.IsPositive() {
		if r.StopLossPercent != nil {
			if percent := decimal.MustParse(*r.StopLossPercent); percent.IsPositive() {
				threshold := average.Mul(decimal.FromInt(1).Sub(mustDivide(percent, decimal.FromInt(100))))
				if mark.LessThanOrEqual(threshold) {
					return newExitSignal(ExitStopLoss, mark, threshold, average, base, nil)
				}
			}
		}

		if r.TakeProfitPercent != nil {
			if percent := decimal.MustParse(*r.TakeProfitPercent); percent.IsPositive() {
				threshold := average.Mul(decimal.FromInt(1).Add(mustDivide(percent, decimal.FromInt(100))))
				if mark.GreaterThanOrEqual(threshold) {
					return newExitSignal(ExitTakeProfit, mark, threshold, average, base, nil)
				}
			}
		}
	}

	if r.RangeLow != nil {
		if low := decimal.MustParse(*r.RangeLow); low.IsPositive() && mark.LessThanOrEqual(low) {
			bound := "low"
			return newExitSignal(ExitRange, mark, low, average, base, &bound)
		}
	}

	if r.RangeHigh != nil {
		if high := decimal.MustParse(*r.RangeHigh); high.IsPositive() && mark.GreaterThanOrEqual(high) {
			bound := "high"
			return newExitSignal(ExitRange, mark, high, average, base, &bound)
		}
	}

	return nil
}

func newExitSignal(rule ExitRule, mark, threshold, average, base decimal.Decimal, bound *string) *ExitSignal {
	return &ExitSignal{
		Rule:              rule,
		MarkPrice:         mark.String(),
		Threshold:         threshold.String(),
		AverageEntryPrice: average.String(),
		BaseInventory:     base.String(),
		Bound:             bound,
	}
}

func trimmedOptional(value *string) *string {
	if value == nil {
		return nil
	}

	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}

func optionalString(value *string) any {
	if value == nil {
		return nil
	}

	return *value
}

func mustDivide(a, b decimal.Decimal) decimal.Decimal {
	quotient, err := a.Div(b)
	if err != nil {
		panic(err)
	}

	return quotient
}
