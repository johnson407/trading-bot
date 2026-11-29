package execution_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/goldenfixture"
)

const fixtureClock = "2026-11-23T00:00:00+00:00"

type exitRuleFixture struct {
	Metadata struct {
		Clock string `json:"clock"`
	} `json:"metadata"`
	ExitGuard struct {
		RuleCases []struct {
			Label string `json:"label"`
			Rules struct {
				StopLossPercent   *string `json:"stop_loss_percent"`
				TakeProfitPercent *string `json:"take_profit_percent"`
				RangeLow          *string `json:"range_low"`
				RangeHigh         *string `json:"range_high"`
			} `json:"rules"`
			Inputs struct {
				MarkPrice         string `json:"mark_price"`
				AverageEntryPrice string `json:"average_entry_price"`
				BaseInventory     string `json:"base_inventory"`
			} `json:"inputs"`
		} `json:"rule_cases"`
	} `json:"exit_guard"`
}

func TestExitRulesGolden(t *testing.T) {
	var fixture exitRuleFixture
	if err := goldenfixture.Load("risk", &fixture); err != nil {
		t.Fatalf("load risk fixture: %v", err)
	}
	if fixture.Metadata.Clock != fixtureClock {
		t.Fatalf("fixture clock = %q, want %q", fixture.Metadata.Clock, fixtureClock)
	}

	var raw map[string]any
	if err := goldenfixture.Load("risk", &raw); err != nil {
		t.Fatalf("reload risk fixture as map: %v", err)
	}
	expectedCases := rawList(t, raw, "exit_guard", "rule_cases")

	for index, testCase := range fixture.ExitGuard.RuleCases {
		t.Run(testCase.Label, func(t *testing.T) {
			rules := execution.NewExitRules(
				testCase.Rules.StopLossPercent,
				testCase.Rules.TakeProfitPercent,
				testCase.Rules.RangeLow,
				testCase.Rules.RangeHigh,
			)
			signal := rules.Evaluate(
				testCase.Inputs.MarkPrice,
				testCase.Inputs.AverageEntryPrice,
				testCase.Inputs.BaseInventory,
			)

			actual := map[string]any{
				"label": testCase.Label,
				"rules": rules.ToArray(),
				"empty": rules.Empty(),
				"inputs": map[string]any{
					"mark_price":          testCase.Inputs.MarkPrice,
					"average_entry_price": testCase.Inputs.AverageEntryPrice,
					"base_inventory":      testCase.Inputs.BaseInventory,
				},
				"signal": signalState(signal),
			}

			assertExpected(t, testCase.Label, expectedCases[index], actual)
		})
	}
}

func rawList(t *testing.T, raw map[string]any, section, key string) []map[string]any {
	t.Helper()

	container, ok := raw[section].(map[string]any)
	if !ok {
		t.Fatalf("fixture section %s missing", section)
	}

	list, ok := container[key].([]any)
	if !ok {
		t.Fatalf("fixture list %s.%s missing", section, key)
	}

	result := make([]map[string]any, 0, len(list))
	for _, item := range list {
		typed, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("fixture item %s.%s is not an object", section, key)
		}
		result = append(result, typed)
	}

	return result
}

func assertExpected(t *testing.T, label string, expected, actual map[string]any) {
	t.Helper()

	projected := make(map[string]any, len(expected))
	for key := range expected {
		projected[key] = normalizeJSONValue(actual[key])
	}

	if reflect.DeepEqual(expected, projected) {
		return
	}

	expectedJSON, _ := json.MarshalIndent(expected, "", "  ")
	actualJSON, _ := json.MarshalIndent(projected, "", "  ")
	t.Fatalf("%s mismatch\nexpected: %s\nactual:   %s", label, expectedJSON, actualJSON)
}

func normalizeJSONValue(value any) any {
	data, err := json.Marshal(value)
	if err != nil {
		return value
	}

	var normalized any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return value
	}

	return normalized
}

func signalState(signal *execution.ExitSignal) any {
	if signal == nil {
		return nil
	}

	var bound any
	if signal.Bound != nil {
		bound = *signal.Bound
	}

	return map[string]any{
		"rule":                string(signal.Rule),
		"label":               signal.Label(),
		"risk_event_type":     signal.RiskEventType(),
		"mark_price":          signal.MarkPrice,
		"threshold":           signal.Threshold,
		"average_entry_price": signal.AverageEntryPrice,
		"base_inventory":      signal.BaseInventory,
		"bound":               bound,
		"context":             signal.Context(),
	}
}
