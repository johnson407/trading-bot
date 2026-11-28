package execution_test

import (
	"fmt"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/goldenfixture"
)

const (
	matchGoldenClock = "2026-11-23T00:00:00+00:00"
	matchGoldenFee   = "0.001"
)

type matchFixtureOrder struct {
	Grid              int    `json:"grid"`
	GridLevelSequence int    `json:"grid_level_sequence"`
	ClientOrderID     string `json:"client_order_id"`
	Side              string `json:"side"`
	Price             string `json:"price"`
	Quantity          string `json:"quantity"`
	FilledQuantity    string `json:"filled_quantity"`
	Status            string `json:"status"`
}

type matchFixtureFill struct {
	ClientOrderID string `json:"client_order_id"`
	Side          string `json:"side"`
	Price         string `json:"price"`
	Quantity      string `json:"quantity"`
	Fee           string `json:"fee"`
	FeeCurrency   string `json:"fee_currency"`
}

type matchQualifyingCase struct {
	Label      string              `json:"label"`
	MarketLast string              `json:"market_last"`
	FeeRate    string              `json:"fee_rate"`
	Orders     []matchFixtureOrder `json:"orders"`
	Fills      []matchFixtureFill  `json:"fills"`
}

type matchTickStep struct {
	Label       string `json:"label"`
	MarketPrice string `json:"market_price"`
	Result      struct {
		Fills int `json:"fills"`
	} `json:"result"`
	Orders []matchFixtureOrder `json:"orders"`
}

type matchFillsFixture struct {
	Format       string `json:"format"`
	Clock        string `json:"clock"`
	DecimalScale int    `json:"decimal_scale"`
	FeeRate      string `json:"fee_rate"`
	Qualifying   struct {
		Cases []matchQualifyingCase `json:"cases"`
	} `json:"qualifying_fills"`
	TickPipeline struct {
		IntraTickPrints map[string][]string `json:"intra_tick_prints"`
		Steps           []matchTickStep     `json:"steps"`
	} `json:"tick_pipeline_cross_and_recross"`
}

type trackedOrder struct {
	order  execution.Order
	status string
}

func TestGoldenMatchQualifyingFills(t *testing.T) {
	var fixture matchFillsFixture
	if err := goldenfixture.Load("paper_fills", &fixture); err != nil {
		t.Fatal(err)
	}

	assertMatchGoldenMetadata(t, fixture)

	if len(fixture.Qualifying.Cases) == 0 {
		t.Fatal("golden fixture has no qualifying_fills cases")
	}

	for _, testCase := range fixture.Qualifying.Cases {
		t.Run(testCase.Label, func(t *testing.T) {
			orders := make([]execution.Order, 0, len(testCase.Orders))
			for _, order := range testCase.Orders {
				if order.Status != "open" && order.Status != "partially_filled" {
					continue
				}
				orders = append(orders, matchExecutionOrder(t, order))
			}

			fills := execution.Match(
				orders,
				execution.PricePath{Last: mustMatchDecimal(t, testCase.MarketLast)},
				mustMatchDecimal(t, testCase.FeeRate),
			)

			if len(fills) != len(testCase.Fills) {
				t.Fatalf("fill count = %d, want %d", len(fills), len(testCase.Fills))
			}

			for index, want := range testCase.Fills {
				got := fills[index]

				if got.ClientOrderID != want.ClientOrderID ||
					string(got.Side) != want.Side ||
					got.Price.String() != want.Price ||
					got.Quantity.String() != want.Quantity ||
					got.Fee.String() != want.Fee {
					t.Fatalf("fill[%d] = {%s %s %s %s %s}, want {%s %s %s %s %s}",
						index,
						got.ClientOrderID, got.Side, got.Price, got.Quantity, got.Fee,
						want.ClientOrderID, want.Side, want.Price, want.Quantity, want.Fee,
					)
				}
			}
		})
	}
}

func TestGoldenMatchFillsCrossAndRecrossBetweenTicks(t *testing.T) {
	var fixture matchFillsFixture
	if err := goldenfixture.Load("paper_fills", &fixture); err != nil {
		t.Fatal(err)
	}

	assertMatchGoldenMetadata(t, fixture)

	scenario := fixture.TickPipeline

	wantSteps := []struct {
		label string
		fills int
	}{
		{label: "initial_tick_95", fills: 0},
		{label: "recross_returns_before_tick_91", fills: 0},
		{label: "tick_observes_89_and_fills_buy", fills: 1},
		{label: "recross_returns_before_tick_109", fills: 0},
		{label: "tick_observes_111_and_fills_sell", fills: 1},
	}

	if len(scenario.Steps) != len(wantSteps) {
		t.Fatalf("step count = %d, want %d", len(scenario.Steps), len(wantSteps))
	}

	// These prints happened between ticks. The pipeline only evaluates the
	// market price observed by the tick, so the later 91/109 tick does not see
	// the 89/111 cross and must not fill.
	if got := scenario.IntraTickPrints["before_91"]; len(got) != 1 || got[0] != "89" {
		t.Fatalf("before_91 intra-tick prints = %v, want [89]", got)
	}

	if got := scenario.IntraTickPrints["before_109"]; len(got) != 1 || got[0] != "111" {
		t.Fatalf("before_109 intra-tick prints = %v, want [111]", got)
	}

	orders := make([]trackedOrder, 0, len(scenario.Steps[0].Orders))
	for index, order := range scenario.Steps[0].Orders {
		if order.ClientOrderID == "" {
			order.ClientOrderID = fmt.Sprintf("grid-%d-level-%d-%d", order.Grid, order.GridLevelSequence, index)
		}

		orders = append(orders, trackedOrder{
			order:  matchExecutionOrder(t, order),
			status: order.Status,
		})
	}

	for index, step := range scenario.Steps {
		expected := wantSteps[index]

		if step.Label != expected.label {
			t.Fatalf("step[%d] label = %q, want %q", index, step.Label, expected.label)
		}

		if step.Result.Fills != expected.fills {
			t.Fatalf("%s fixture result fills = %d, want %d", step.Label, step.Result.Fills, expected.fills)
		}

		eligible := make([]execution.Order, 0, len(orders))
		for _, tracked := range orders {
			if tracked.status == "open" || tracked.status == "partially_filled" {
				eligible = append(eligible, tracked.order)
			}
		}

		fills := execution.Match(
			eligible,
			execution.PricePath{Last: mustMatchDecimal(t, step.MarketPrice)},
			mustMatchDecimal(t, fixture.FeeRate),
		)

		if len(fills) != expected.fills {
			t.Fatalf("%s: fill count = %d, want %d", step.Label, len(fills), expected.fills)
		}

		switch step.Label {
		case "recross_returns_before_tick_91", "recross_returns_before_tick_109":
			if len(fills) != 0 {
				t.Fatalf("%s: intra-tick print must not fill a returning market", step.Label)
			}
		case "tick_observes_89_and_fills_buy":
			assertMatchFill(t, fills[0], "buy", "89", "1", "0.089")
		case "tick_observes_111_and_fills_sell":
			assertMatchFill(t, fills[0], "sell", "111", "1", "0.111")
		}

		applyMatchFills(t, step.Label, orders, fills)
		assertMatchOrderPrefix(t, step.Label, orders, step.Orders)
	}
}

func assertMatchGoldenMetadata(t *testing.T, fixture matchFillsFixture) {
	t.Helper()

	if fixture.Format != "php-golden-engine/1" {
		t.Fatalf("fixture format = %q, want php-golden-engine/1", fixture.Format)
	}

	if fixture.Clock != matchGoldenClock {
		t.Fatalf("fixture clock = %q, want %q", fixture.Clock, matchGoldenClock)
	}

	if fixture.DecimalScale != decimal.Scale {
		t.Fatalf("fixture decimal scale = %d, want %d", fixture.DecimalScale, decimal.Scale)
	}

	if fixture.FeeRate != matchGoldenFee {
		t.Fatalf("fixture fee rate = %q, want %q", fixture.FeeRate, matchGoldenFee)
	}
}

func matchExecutionOrder(t *testing.T, order matchFixtureOrder) execution.Order {
	t.Helper()

	sequence := order.GridLevelSequence

	return execution.Order{
		ClientOrderID:  order.ClientOrderID,
		Side:           execution.Side(order.Side),
		Price:          mustMatchDecimal(t, order.Price),
		Quantity:       mustMatchDecimal(t, order.Quantity),
		FilledQuantity: mustMatchDecimal(t, order.FilledQuantity),
		LevelSequence:  &sequence,
	}
}

func applyMatchFills(t *testing.T, label string, orders []trackedOrder, fills []execution.Fill) {
	t.Helper()

	for _, fill := range fills {
		found := false

		for index := range orders {
			if orders[index].order.ClientOrderID != fill.ClientOrderID {
				continue
			}

			orders[index].order.FilledQuantity = orders[index].order.FilledQuantity.Add(fill.Quantity)
			if orders[index].order.FilledQuantity.GreaterThanOrEqual(orders[index].order.Quantity) {
				orders[index].status = "filled"
			} else {
				orders[index].status = "partially_filled"
			}

			found = true

			break
		}

		if !found {
			t.Fatalf("%s: fill references unknown client order id %q", label, fill.ClientOrderID)
		}
	}
}

func assertMatchFill(t *testing.T, fill execution.Fill, side, price, quantity, fee string) {
	t.Helper()

	if string(fill.Side) != side || fill.Price.String() != price ||
		fill.Quantity.String() != quantity || fill.Fee.String() != fee {
		t.Fatalf("fill = {%s %s %s %s}, want {%s %s %s %s}",
			fill.Side, fill.Price, fill.Quantity, fill.Fee, side, price, quantity, fee,
		)
	}
}

func assertMatchOrderPrefix(t *testing.T, label string, actual []trackedOrder, expected []matchFixtureOrder) {
	t.Helper()

	if len(expected) < len(actual) {
		t.Fatalf("%s: fixture has %d orders, need at least %d", label, len(expected), len(actual))
	}

	for index := range actual {
		got := actual[index]
		want := expected[index]

		if string(got.order.Side) != want.Side ||
			fixedMatch(t, got.order.Price) != want.Price ||
			fixedMatch(t, got.order.Quantity) != want.Quantity ||
			fixedMatch(t, got.order.FilledQuantity) != want.FilledQuantity ||
			got.status != want.Status {
			t.Fatalf("%s: order[%d] = {%s %s %s %s %s}, want {%s %s %s %s %s}",
				label, index,
				got.order.Side, fixedMatch(t, got.order.Price), fixedMatch(t, got.order.Quantity),
				fixedMatch(t, got.order.FilledQuantity), got.status,
				want.Side, want.Price, want.Quantity, want.FilledQuantity, want.Status,
			)
		}
	}
}

func fixedMatch(t *testing.T, value decimal.Decimal) string {
	t.Helper()

	formatted, err := value.ToFixed(decimal.Scale)
	if err != nil {
		t.Fatal(err)
	}

	return formatted
}

func mustMatchDecimal(t *testing.T, value string) decimal.Decimal {
	t.Helper()

	parsed, err := decimal.Parse(value)
	if err != nil {
		t.Fatal(err)
	}

	return parsed
}
