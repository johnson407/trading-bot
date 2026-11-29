package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func TestAdmitCapitalBoundaryIncludesFee(t *testing.T) {
	limits := execution.AdmissionLimits{
		FeeRate:             d("0.001"),
		MaxPositionNotional: d("1000"),
		MaxOpenOrders:       10,
	}
	state := execution.AdmissionState{FreeQuote: d("90")}

	allowed := execution.Admit(execution.Candidate{Side: execution.SideBuy, Price: d("10"), Quantity: d("8.99")}, state, limits)
	if !allowed.Allowed {
		t.Fatalf("expected boundary order to be allowed, got %s", allowed.Reason)
	}

	rejected := execution.Admit(execution.Candidate{Side: execution.SideBuy, Price: d("10"), Quantity: d("9")}, state, limits)
	if rejected.Allowed || rejected.Reason != execution.ReasonInsufficientCapital {
		t.Fatalf("expected insufficient capital, got %+v", rejected)
	}
}

func TestAdmitReservesFeesOnRestingBuys(t *testing.T) {
	limits := execution.AdmissionLimits{FeeRate: d("0.001"), MaxPositionNotional: d("1000"), MaxOpenOrders: 10}
	state := execution.AdmissionState{
		FreeQuote:       d("100"),
		OpenBuyNotional: d("50"),
		OpenBuyFee:      d("0.05"),
	}

	verdict := execution.Admit(execution.Candidate{Side: execution.SideBuy, Price: d("10"), Quantity: d("5")}, state, limits)
	if verdict.Allowed || verdict.Reason != execution.ReasonInsufficientCapital {
		t.Fatalf("expected resting fees to consume capital, got %+v", verdict)
	}
}

func TestAdmitPositionNotional(t *testing.T) {
	limits := execution.AdmissionLimits{FeeRate: d("0"), MaxPositionNotional: d("100"), MaxOpenOrders: 10}
	state := execution.AdmissionState{FreeQuote: d("1000"), BaseInventory: d("5")}

	buy := execution.Admit(execution.Candidate{Side: execution.SideBuy, Price: d("10"), Quantity: d("6")}, state, limits)
	if buy.Allowed || buy.Reason != execution.ReasonPositionLimit {
		t.Fatalf("expected position limit, got %+v", buy)
	}

	sell := execution.Admit(execution.Candidate{Side: execution.SideSell, Price: d("10"), Quantity: d("6")}, state, limits)
	if !sell.Allowed {
		t.Fatalf("expected sell to reduce projected notional, got %s", sell.Reason)
	}
}

func TestAdmitOpenOrderLimit(t *testing.T) {
	limits := execution.AdmissionLimits{MaxPositionNotional: d("1000"), MaxOpenOrders: 2}
	state := execution.AdmissionState{FreeQuote: d("1000"), OpenOrderCount: 2}

	verdict := execution.Admit(execution.Candidate{Side: execution.SideBuy, Price: d("10"), Quantity: d("1")}, state, limits)
	if verdict.Allowed || verdict.Reason != execution.ReasonOpenOrderLimit {
		t.Fatalf("expected open-order limit, got %+v", verdict)
	}
}

func TestAdmitRejectsInvalidOrder(t *testing.T) {
	limits := execution.AdmissionLimits{MaxPositionNotional: d("1000"), MaxOpenOrders: 2}
	state := execution.AdmissionState{FreeQuote: d("1000")}

	for _, candidate := range []execution.Candidate{
		{Side: execution.SideBuy, Price: decimal.Zero(), Quantity: d("1")},
		{Side: execution.SideBuy, Price: d("10"), Quantity: decimal.Zero()},
		{Side: "hold", Price: d("10"), Quantity: d("1")},
	} {
		verdict := execution.Admit(candidate, state, limits)
		if verdict.Allowed || verdict.Reason != execution.ReasonInvalidOrder {
			t.Fatalf("expected invalid order for %+v, got %+v", candidate, verdict)
		}
	}
}
