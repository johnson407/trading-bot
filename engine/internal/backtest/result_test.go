package backtest

import (
	"math"
	"strconv"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

func TestDownsampleMatchesPHPIndices(t *testing.T) {
	equity := make([]EquityPoint, 2001)
	for index := range equity {
		equity[index] = EquityPoint{Equity: decimal.FromInt(index)}
	}

	downsampled := Downsample(equity, 1000)
	if len(downsampled) != 1000 {
		t.Fatalf("len = %d, want 1000", len(downsampled))
	}

	for index, point := range downsampled {
		source := int(math.Floor(float64(index)*2000/999 + 0.5))
		if point.Equity.String() != strconv.Itoa(source) {
			t.Fatalf("point %d = %s, want source %d", index, point.Equity.String(), source)
		}
	}

	if downsampled[0].Equity.String() != "0" || downsampled[len(downsampled)-1].Equity.String() != "2000" {
		t.Fatal("downsample did not keep first and last points")
	}
}

func TestDownsampleKeepsSmallSeries(t *testing.T) {
	equity := []EquityPoint{{Equity: decimal.FromInt(1)}, {Equity: decimal.FromInt(2)}}

	if got := Downsample(equity, 1); len(got) != len(equity) {
		t.Fatalf("maxPoints < 2 truncated to %d points", len(got))
	}
	if got := Downsample(equity, 10); len(got) != len(equity) {
		t.Fatalf("small series truncated to %d points", len(got))
	}
}

func TestDrawdownTrackerEmptyAndSinglePoint(t *testing.T) {
	emptyTracker := newDrawdownTracker()
	empty := emptyTracker.Summary()
	if empty.amount.String() != "0" || empty.percent.String() != "0" {
		t.Fatalf("empty drawdown = %s/%s, want 0/0", empty.amount.String(), empty.percent.String())
	}

	single := newDrawdownTracker()
	single.Observe(decimal.FromInt(100))
	summary := single.Summary()
	if summary.amount.String() != "0" || summary.percent.String() != "0" {
		t.Fatalf("single-point drawdown = %s/%s, want 0/0", summary.amount.String(), summary.percent.String())
	}
}

func TestDrawdownTrackerMatchesFullSeries(t *testing.T) {
	values := []string{"100", "120", "90", "150", "60", "60", "80", "200", "50"}
	points := make([]EquityPoint, 0, len(values))
	tracker := newDrawdownTracker()

	for _, value := range values {
		parsed, err := decimal.Of(value)
		if err != nil {
			t.Fatalf("decimal.Of(%q): %v", value, err)
		}
		points = append(points, EquityPoint{Equity: parsed})
		tracker.Observe(parsed)
	}

	wantAmount, wantPercent := referenceDrawdown(points)
	got := tracker.Summary()
	if got.amount.String() != wantAmount.String() || got.percent.String() != wantPercent.String() {
		t.Fatalf("tracker = %s/%s, reference = %s/%s",
			got.amount.String(), got.percent.String(), wantAmount.String(), wantPercent.String())
	}
}

// referenceDrawdown is the pre-change post-loop scan, kept as the oracle.
func referenceDrawdown(equity []EquityPoint) (decimal.Decimal, decimal.Decimal) {
	if len(equity) == 0 {
		return decimal.Zero(), decimal.Zero()
	}

	peak := equity[0].Equity
	worst := decimal.Zero()
	worstPercent := decimal.Zero()

	for _, point := range equity {
		if point.Equity.GreaterThan(peak) {
			peak = point.Equity
		}
		current := peak.Sub(point.Equity)
		if current.GreaterThan(worst) {
			worst = current
			if peak.IsPositive() {
				if ratio, err := current.Div(peak); err == nil {
					worstPercent = ratio.Mul(decimal.FromInt(100))
				} else {
					worstPercent = decimal.Zero()
				}
			} else {
				worstPercent = decimal.Zero()
			}
		}
	}

	return worst, worstPercent
}
