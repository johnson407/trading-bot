package execution_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

type parityFixture struct {
	Admission       []admissionCase  `json:"admission"`
	Risk            []riskCase       `json:"risk"`
	Fill            []fillCase       `json:"fill"`
	Grid            []gridCase       `json:"grid"`
	Accounting      []accountingCase `json:"accounting"`
	VenueAccounting []liveVenueCase  `json:"venue_accounting"`
	Resolution      []resolutionCase `json:"resolution"`
}

type orderFixture struct {
	ClientOrderID string `json:"client_order_id"`
	Side          string `json:"side"`
	Price         string `json:"price"`
	Quantity      string `json:"quantity"`
	LevelSequence *int   `json:"level_sequence"`
}

type levelFixture struct {
	Sequence int    `json:"sequence"`
	Price    string `json:"price"`
	Side     string `json:"side"`
}

type admissionStateFixture struct {
	FreeQuote       string `json:"free_quote"`
	BaseInventory   string `json:"base_inventory"`
	OpenBuyNotional string `json:"open_buy_notional"`
	OpenBuyFee      string `json:"open_buy_fee"`
	OpenOrderCount  int    `json:"open_order_count"`
}

type admissionLimitsFixture struct {
	FeeRate             string `json:"fee_rate"`
	MaxPositionNotional string `json:"max_position_notional"`
	MaxOpenOrders       int    `json:"max_open_orders"`
}

type admissionCase struct {
	Label     string                 `json:"label"`
	Candidate orderFixture           `json:"candidate"`
	State     admissionStateFixture  `json:"state"`
	Limits    admissionLimitsFixture `json:"limits"`
	Expect    map[string]any         `json:"expect"`
}

type riskCase struct {
	Label string `json:"label"`
	State struct {
		RealizedPnL      string `json:"realized_pnl"`
		DayStartRealized string `json:"day_start_realized"`
		MarkPrice        string `json:"mark_price"`
		AverageEntry     string `json:"average_entry"`
		BaseInventory    string `json:"base_inventory"`
		DailyLoss        string `json:"daily_loss"`
	} `json:"state"`
	Limits struct {
		DailyLossLimit    string `json:"daily_loss_limit"`
		StopLossPercent   string `json:"stop_loss_percent"`
		TakeProfitPercent string `json:"take_profit_percent"`
		RangeLow          string `json:"range_low"`
		RangeHigh         string `json:"range_high"`
	} `json:"limits"`
	Expect map[string]any `json:"expect"`
}

type fillExpect struct {
	ClientOrderID string `json:"client_order_id"`
	Price         string `json:"price"`
	Quantity      string `json:"quantity"`
	Fee           string `json:"fee"`
	QuoteFee      string `json:"quote_fee"`
}

type fillCase struct {
	Label   string         `json:"label"`
	Orders  []orderFixture `json:"orders"`
	Last    string         `json:"last"`
	FeeRate string         `json:"fee_rate"`
	Expect  struct {
		Fills []fillExpect `json:"fills"`
	} `json:"expect"`
}

type gridStateFixture struct {
	Levels     []levelFixture `json:"levels"`
	OpenOrders []orderFixture `json:"open_orders"`
}

type gridCase struct {
	Label   string           `json:"label"`
	Current gridStateFixture `json:"current"`
	Desired []levelFixture   `json:"desired"`
	Expect  struct {
		Replaced      bool           `json:"replaced"`
		Placements    []levelFixture `json:"placements"`
		Cancellations []orderFixture `json:"cancellations"`
	} `json:"expect"`
}

type accountingFill struct {
	Side     string `json:"side"`
	Price    string `json:"price"`
	Quantity string `json:"quantity"`
	Fee      string `json:"fee"`
	QuoteFee string `json:"quote_fee"`
	BaseFee  string `json:"base_fee"`
}

type accountingCase struct {
	Label   string           `json:"label"`
	Capital string           `json:"capital"`
	Fills   []accountingFill `json:"fills"`
	Expect  map[string]any   `json:"expect"`
}

type liveVenueCase struct {
	Label     string                 `json:"label"`
	Candidate orderFixture           `json:"candidate"`
	State     admissionStateFixture  `json:"state"`
	Limits    admissionLimitsFixture `json:"limits"`
	Current   gridStateFixture       `json:"current"`
	Desired   []levelFixture         `json:"desired"`
	Fill      accountingFill         `json:"fill"`
	Expect    struct {
		Admitted    bool   `json:"admitted"`
		Replaced    bool   `json:"replaced"`
		Base        string `json:"base"`
		Quote       string `json:"quote"`
		RealizedPnL string `json:"realized_pnl"`
		Fees        string `json:"fees"`
	} `json:"expect"`
}

type resolutionCase struct {
	Label  string `json:"label"`
	Key    string `json:"key"`
	Expect struct {
		Registered bool `json:"registered"`
		Error      bool `json:"error"`
	} `json:"expect"`
}

func TestParityKernel(t *testing.T) {
	if err := runParityFixture(filepath.Join("testdata", "parity_cases.json")); err != nil {
		t.Fatal(err)
	}
}

func TestParityNegativeFixtureIsRejected(t *testing.T) {
	err := runParityFixture(filepath.Join("testdata", "parity_divergent.json"))
	if err == nil {
		t.Fatal("divergent parity fixture was accepted")
	}
}

func runParityFixture(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read parity fixture: %w", err)
	}

	var fixture parityFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		return fmt.Errorf("decode parity fixture: %w", err)
	}

	for _, testCase := range fixture.Admission {
		verdict := execution.Admit(
			execution.Candidate{
				Side:     execution.Side(testCase.Candidate.Side),
				Price:    decimal.MustParse(testCase.Candidate.Price),
				Quantity: decimal.MustParse(testCase.Candidate.Quantity),
			},
			execution.AdmissionState{
				FreeQuote:       decimal.MustParse(testCase.State.FreeQuote),
				BaseInventory:   decimal.MustParse(testCase.State.BaseInventory),
				OpenBuyNotional: decimal.MustParse(testCase.State.OpenBuyNotional),
				OpenBuyFee:      decimal.MustParse(testCase.State.OpenBuyFee),
				OpenOrderCount:  testCase.State.OpenOrderCount,
			},
			execution.AdmissionLimits{
				FeeRate:             decimal.MustParse(testCase.Limits.FeeRate),
				MaxPositionNotional: decimal.MustParse(testCase.Limits.MaxPositionNotional),
				MaxOpenOrders:       testCase.Limits.MaxOpenOrders,
			},
		)
		if err := assertParity(testCase.Label, testCase.Expect, map[string]any{
			"allowed": verdict.Allowed,
			"reason":  verdict.Reason,
		}); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.Risk {
		decision := execution.CheckRisk(
			execution.RiskState{
				RealizedPnL:      decimal.MustParse(testCase.State.RealizedPnL),
				DayStartRealized: decimal.MustParse(testCase.State.DayStartRealized),
				MarkPrice:        decimal.MustParse(testCase.State.MarkPrice),
				AverageEntry:     decimal.MustParse(testCase.State.AverageEntry),
				BaseInventory:    decimal.MustParse(testCase.State.BaseInventory),
				DailyLoss:        optionalDecimal(testCase.State.DailyLoss),
			},
			execution.RiskLimits{
				DailyLossLimit: decimal.MustParse(testCase.Limits.DailyLossLimit),
				ExitRules: execution.NewExitRules(
					optionalString(testCase.Limits.StopLossPercent),
					optionalString(testCase.Limits.TakeProfitPercent),
					optionalString(testCase.Limits.RangeLow),
					optionalString(testCase.Limits.RangeHigh),
				),
			},
		)
		if err := assertParity(testCase.Label, testCase.Expect, map[string]any{
			"action": string(decision.Action),
			"reason": decision.Reason,
		}); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.Fill {
		fills := execution.Match(
			orders(testCase.Orders),
			execution.PricePath{Last: decimal.MustParse(testCase.Last)},
			decimal.MustParse(testCase.FeeRate),
		)
		actual := make([]map[string]any, 0, len(fills))
		for _, fill := range fills {
			actual = append(actual, map[string]any{
				"client_order_id": fill.ClientOrderID,
				"price":           fill.Price.String(),
				"quantity":        fill.Quantity.String(),
				"fee":             fill.Fee.String(),
				"quote_fee":       fill.QuoteFee.String(),
			})
		}
		expected := make([]map[string]any, 0, len(testCase.Expect.Fills))
		for _, fill := range testCase.Expect.Fills {
			expected = append(expected, map[string]any{
				"client_order_id": fill.ClientOrderID,
				"price":           fill.Price,
				"quantity":        fill.Quantity,
				"fee":             fill.Fee,
				"quote_fee":       fill.QuoteFee,
			})
		}
		if err := assertParity(testCase.Label, map[string]any{"fills": expected}, map[string]any{"fills": actual}); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.Grid {
		change := execution.Reconcile(
			execution.GridState{
				Levels:     levels(testCase.Current.Levels),
				OpenOrders: orders(testCase.Current.OpenOrders),
			},
			levels(testCase.Desired),
		)
		actual := map[string]any{
			"replaced":      change.Replaced,
			"placements":    placements(change.Placements),
			"cancellations": cancellations(change.Cancellations),
		}
		expected := map[string]any{
			"replaced":      testCase.Expect.Replaced,
			"placements":    expectedPlacements(testCase.Expect.Placements),
			"cancellations": expectedOrders(testCase.Expect.Cancellations),
		}
		if err := assertParity(testCase.Label, expected, actual); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.Accounting {
		portfolio := execution.Portfolio{
			Base:         decimal.Zero(),
			Quote:        decimal.MustParse(testCase.Capital),
			AverageEntry: decimal.Zero(),
			RealizedPnL:  decimal.Zero(),
			Fees:         decimal.Zero(),
		}
		for _, fill := range testCase.Fills {
			if err := portfolio.Apply(execution.Fill{
				Side:     execution.Side(fill.Side),
				Price:    decimal.MustParse(fill.Price),
				Quantity: decimal.MustParse(fill.Quantity),
				Fee:      decimal.MustParse(fill.Fee),
				QuoteFee: decimal.MustParse(fill.QuoteFee),
				BaseFee:  decimalOrZero(fill.BaseFee),
			}); err != nil {
				return err
			}
		}
		if err := assertParity(testCase.Label, testCase.Expect, portfolioValues(portfolio)); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.VenueAccounting {
		verdict := execution.Admit(
			execution.Candidate{
				Side:     execution.Side(testCase.Candidate.Side),
				Price:    decimal.MustParse(testCase.Candidate.Price),
				Quantity: decimal.MustParse(testCase.Candidate.Quantity),
			},
			execution.AdmissionState{
				FreeQuote:       decimal.MustParse(testCase.State.FreeQuote),
				BaseInventory:   decimal.MustParse(testCase.State.BaseInventory),
				OpenBuyNotional: decimal.MustParse(testCase.State.OpenBuyNotional),
				OpenBuyFee:      decimal.MustParse(testCase.State.OpenBuyFee),
				OpenOrderCount:  testCase.State.OpenOrderCount,
			},
			execution.AdmissionLimits{
				FeeRate:             decimal.MustParse(testCase.Limits.FeeRate),
				MaxPositionNotional: decimal.MustParse(testCase.Limits.MaxPositionNotional),
				MaxOpenOrders:       testCase.Limits.MaxOpenOrders,
			},
		)
		change := execution.Reconcile(
			execution.GridState{
				Levels:     levels(testCase.Current.Levels),
				OpenOrders: orders(testCase.Current.OpenOrders),
			},
			levels(testCase.Desired),
		)
		portfolio := execution.Portfolio{
			Base:         decimal.Zero(),
			Quote:        decimal.MustParse(testCase.State.FreeQuote),
			AverageEntry: decimal.Zero(),
			RealizedPnL:  decimal.Zero(),
			Fees:         decimal.Zero(),
		}
		if err := portfolio.Apply(execution.Fill{
			Side:     execution.Side(testCase.Fill.Side),
			Price:    decimal.MustParse(testCase.Fill.Price),
			Quantity: decimal.MustParse(testCase.Fill.Quantity),
			Fee:      decimal.MustParse(testCase.Fill.Fee),
			QuoteFee: decimal.MustParse(testCase.Fill.QuoteFee),
			BaseFee:  decimalOrZero(testCase.Fill.BaseFee),
		}); err != nil {
			return err
		}
		actual := portfolioValues(portfolio)
		actual["admitted"] = verdict.Allowed
		actual["replaced"] = change.Replaced
		if err := assertParity(testCase.Label, map[string]any{
			"admitted":     testCase.Expect.Admitted,
			"replaced":     testCase.Expect.Replaced,
			"base":         testCase.Expect.Base,
			"quote":        testCase.Expect.Quote,
			"realized_pnl": testCase.Expect.RealizedPnL,
			"fees":         testCase.Expect.Fees,
		}, actual); err != nil {
			return err
		}
	}

	for _, testCase := range fixture.Resolution {
		implementation, err := strategy.NewStrategy(testCase.Key)
		actual := map[string]any{
			"registered": err == nil,
			"error":      err != nil,
		}
		if err == nil {
			actual["registered"] = implementation.Key() == testCase.Key
		}
		if err := assertParity(testCase.Label, map[string]any{
			"registered": testCase.Expect.Registered,
			"error":      testCase.Expect.Error,
		}, actual); err != nil {
			return err
		}
	}

	return nil
}

func assertParity(label string, expected, actual map[string]any) error {
	projected := make(map[string]any, len(expected))
	for key := range expected {
		projected[key] = actual[key]
	}
	if reflect.DeepEqual(expected, projected) {
		return nil
	}

	expectedJSON, _ := json.MarshalIndent(expected, "", "  ")
	actualJSON, _ := json.MarshalIndent(projected, "", "  ")
	return fmt.Errorf("%s mismatch\nexpected: %s\nactual:   %s", label, expectedJSON, actualJSON)
}

func orders(fixtures []orderFixture) []execution.Order {
	result := make([]execution.Order, 0, len(fixtures))
	for _, fixture := range fixtures {
		result = append(result, execution.Order{
			ClientOrderID: fixture.ClientOrderID,
			Side:          execution.Side(fixture.Side),
			Price:         decimal.MustParse(fixture.Price),
			Quantity:      decimal.MustParse(fixture.Quantity),
			LevelSequence: fixture.LevelSequence,
		})
	}

	return result
}

func levels(fixtures []levelFixture) []execution.Level {
	result := make([]execution.Level, 0, len(fixtures))
	for _, fixture := range fixtures {
		result = append(result, execution.Level{
			Sequence: fixture.Sequence,
			Price:    decimal.MustParse(fixture.Price),
			Side:     execution.Side(fixture.Side),
		})
	}

	return result
}

func placements(levels []execution.Level) []map[string]any {
	result := make([]map[string]any, 0, len(levels))
	for _, level := range levels {
		result = append(result, map[string]any{
			"sequence": level.Sequence,
			"price":    level.Price.String(),
			"side":     string(level.Side),
		})
	}

	return result
}

func expectedPlacements(levels []levelFixture) []map[string]any {
	result := make([]map[string]any, 0, len(levels))
	for _, level := range levels {
		result = append(result, map[string]any{
			"sequence": level.Sequence,
			"price":    level.Price,
			"side":     level.Side,
		})
	}

	return result
}

func cancellations(orders []execution.Order) []map[string]any {
	result := make([]map[string]any, 0, len(orders))
	for _, order := range orders {
		result = append(result, map[string]any{
			"client_order_id": order.ClientOrderID,
			"side":            string(order.Side),
			"price":           order.Price.String(),
			"quantity":        order.Quantity.String(),
			"level_sequence":  order.LevelSequence,
		})
	}

	return result
}

func expectedOrders(fixtures []orderFixture) []map[string]any {
	result := make([]map[string]any, 0, len(fixtures))
	for _, order := range fixtures {
		result = append(result, map[string]any{
			"client_order_id": order.ClientOrderID,
			"side":            order.Side,
			"price":           order.Price,
			"quantity":        order.Quantity,
			"level_sequence":  order.LevelSequence,
		})
	}

	return result
}

func portfolioValues(portfolio execution.Portfolio) map[string]any {
	return map[string]any{
		"base":          portfolio.Base.String(),
		"quote":         portfolio.Quote.String(),
		"average_entry": portfolio.AverageEntry.String(),
		"realized_pnl":  portfolio.RealizedPnL.String(),
		"fees":          portfolio.Fees.String(),
	}
}

func decimalOrZero(raw string) decimal.Decimal {
	if raw == "" {
		return decimal.Zero()
	}

	return decimal.MustParse(raw)
}

func optionalDecimal(raw string) *decimal.Decimal {
	if raw == "" {
		return nil
	}
	value := decimal.MustParse(raw)

	return &value
}

func optionalString(raw string) *string {
	if raw == "" {
		return nil
	}

	return &raw
}
