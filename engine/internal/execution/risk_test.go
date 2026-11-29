package execution_test

import (
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/execution"
)

func ptr(value string) *string {
	return &value
}

func TestCheckRiskDailyLoss(t *testing.T) {
	limits := execution.RiskLimits{DailyLossLimit: d("5")}

	breach := execution.CheckRisk(execution.RiskState{
		RealizedPnL: d("-5"),
		MarkPrice:   d("100"),
	}, limits)
	if breach.Action != execution.RiskPauseAndCancel || breach.Reason != "risk.daily_loss" {
		t.Fatalf("expected daily-loss pause, got %+v", breach)
	}
	assertDecimal(t, "loss", breach.Loss, d("5"))

	clear := execution.CheckRisk(execution.RiskState{
		RealizedPnL: d("-4.99"),
		MarkPrice:   d("100"),
	}, limits)
	if clear.Action != execution.RiskNone {
		t.Fatalf("expected no risk action, got %+v", clear)
	}
}

func TestCheckRiskUsesDayStartBaselineAndUnrealized(t *testing.T) {
	limits := execution.RiskLimits{DailyLossLimit: d("5")}

	reset := execution.CheckRisk(execution.RiskState{
		RealizedPnL:      d("10"),
		DayStartRealized: d("10"),
		MarkPrice:        d("100"),
	}, limits)
	if reset.Action != execution.RiskNone {
		t.Fatalf("expected reset baseline to clear historical profit, got %+v", reset)
	}

	unrealized := execution.CheckRisk(execution.RiskState{
		BaseInventory: d("1"),
		AverageEntry:  d("100"),
		MarkPrice:     d("90"),
	}, limits)
	if unrealized.Action != execution.RiskPauseAndCancel {
		t.Fatalf("expected unrealized loss to breach, got %+v", unrealized)
	}
}

func TestCheckRiskUsesSuppliedAggregateLoss(t *testing.T) {
	loss := d("7")
	decision := execution.CheckRisk(execution.RiskState{DailyLoss: &loss}, execution.RiskLimits{DailyLossLimit: d("5")})
	if decision.Action != execution.RiskPauseAndCancel || decision.Reason != "risk.daily_loss" {
		t.Fatalf("expected aggregate daily-loss pause, got %+v", decision)
	}
	assertDecimal(t, "loss", decision.Loss, d("7"))

	clearLoss := d("2")
	clear := execution.CheckRisk(execution.RiskState{DailyLoss: &clearLoss}, execution.RiskLimits{DailyLossLimit: d("5")})
	if clear.Action != execution.RiskNone {
		t.Fatalf("expected aggregate loss under the limit, got %+v", clear)
	}
}

func TestCheckRiskProtectiveExitPrecedesDailyLoss(t *testing.T) {
	limits := execution.RiskLimits{
		DailyLossLimit: d("1"),
		ExitRules: execution.NewExitRules(
			ptr("10"),
			ptr("10"),
			nil,
			nil,
		),
	}

	decision := execution.CheckRisk(execution.RiskState{
		RealizedPnL:   d("-100"),
		BaseInventory: d("1"),
		AverageEntry:  d("100"),
		MarkPrice:     d("89"),
	}, limits)

	if decision.Action != execution.RiskPauseAndCancel || decision.Signal == nil {
		t.Fatalf("expected protective exit, got %+v", decision)
	}
	if decision.Signal.Rule != execution.ExitStopLoss {
		t.Fatalf("rule = %s, want stop loss", decision.Signal.Rule)
	}
	if decision.Reason != "risk.stop_loss_triggered" {
		t.Fatalf("reason = %s", decision.Reason)
	}
}

func TestCheckRiskTakeProfitAndRangeExits(t *testing.T) {
	takeProfit := execution.RiskLimits{ExitRules: execution.NewExitRules(nil, ptr("10"), nil, nil)}
	decision := execution.CheckRisk(execution.RiskState{
		BaseInventory: d("1"),
		AverageEntry:  d("100"),
		MarkPrice:     d("111"),
	}, takeProfit)
	if decision.Signal == nil || decision.Signal.Rule != execution.ExitTakeProfit {
		t.Fatalf("expected take-profit, got %+v", decision)
	}

	rangeExit := execution.RiskLimits{ExitRules: execution.NewExitRules(nil, nil, nil, ptr("120"))}
	decision = execution.CheckRisk(execution.RiskState{MarkPrice: d("121")}, rangeExit)
	if decision.Signal == nil || decision.Signal.Rule != execution.ExitRange {
		t.Fatalf("expected range exit, got %+v", decision)
	}
}

func TestCheckRiskPausesAtZeroDailyLimit(t *testing.T) {
	decision := execution.CheckRisk(execution.RiskState{
		RealizedPnL: d("-1000"),
		MarkPrice:   d("100"),
	}, execution.RiskLimits{})

	if decision.Action != execution.RiskPauseAndCancel || decision.Reason != "risk.daily_loss" {
		t.Fatalf("expected a zero daily limit to pause, got %+v", decision)
	}
}
