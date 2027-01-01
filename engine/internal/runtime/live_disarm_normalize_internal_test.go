package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func normalizeTestLevels(prices ...string) []GridLevel {
	levels := make([]GridLevel, 0, len(prices))
	for index, price := range prices {
		levels = append(levels, GridLevel{
			Sequence: index + 1,
			Price:    decimal.MustParse(price),
			Side:     SideBuy,
		})
	}

	return levels
}

func pricePrecisionRules(precision int) exchange.Rules {
	return exchange.Rules{PricePrecision: precision}
}

func TestNormalizeDisarmedLevelsMapsRoundedKeyAndPairToPlanPrices(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"49573.47": map[string]any{"side": "sell", "pair": "49081.43"},
		},
	})
	levels := normalizeTestLevels("49081.4328358208955224", "49573.4742")
	state.Version = 3

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected normalization to change the legacy state")
	}
	entries, ok := normalized.Get("disarmed_levels", nil).(map[string]any)
	if !ok {
		t.Fatalf("disarmed_levels = %#v, want map", normalized.Get("disarmed_levels", nil))
	}
	entry, ok := entries["49573.4742"].(map[string]any)
	if !ok {
		t.Fatalf("normalized entries = %#v, want canonical sell key", entries)
	}
	if _, present := entries["49573.47"]; present {
		t.Fatalf("legacy rounded key still present: %#v", entries)
	}
	if entry["side"] != "sell" || entry["pair"] != "49081.4328358208955224" {
		t.Fatalf("normalized entry = %#v, want side sell pair plan buy price", entry)
	}
	if normalized.Version != 3 {
		t.Fatalf("version = %d, want 3", normalized.Version)
	}

	again, changedAgain := normalizeDisarmedLevels(normalized, levels, pricePrecisionRules(2))
	if changedAgain || !sameStrategyState(normalized, again) {
		t.Fatalf("second normalization changed state: changed=%v state=%#v", changedAgain, again)
	}
}

func TestNormalizeDisarmedLevelsAmbiguousKeyDisarmsEveryCandidate(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"100": map[string]any{"side": "sell", "pair": "120"},
		},
	})
	levels := normalizeTestLevels("100.001", "100.004", "120")

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected normalization to change the ambiguous legacy key")
	}
	entries, ok := normalized.Get("disarmed_levels", nil).(map[string]any)
	if !ok {
		t.Fatalf("disarmed_levels = %#v, want map", normalized.Get("disarmed_levels", nil))
	}
	for _, key := range []string{"100.001", "100.004"} {
		entry, ok := entries[key].(map[string]any)
		if !ok {
			t.Fatalf("missing disarmed candidate %s: %#v", key, entries)
		}
		if entry["side"] != "sell" || entry["pair"] != "120" {
			t.Fatalf("candidate %s entry = %#v, want side sell pair 120", key, entry)
		}
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %#v, want exactly the two candidates", entries)
	}
}

func TestNormalizeDisarmedLevelsAmbiguousPairIsClearedAndSurvivesPruning(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"100.001": map[string]any{"side": "sell", "pair": "100.00"},
		},
	})
	levels := normalizeTestLevels("100.001", "100.004")

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected ambiguous pair normalization to clear the pair")
	}
	entries, _ := normalized.Get("disarmed_levels", nil).(map[string]any)
	entry, ok := entries["100.001"].(map[string]any)
	if !ok {
		t.Fatalf("normalized entries = %#v, want key 100.001", entries)
	}
	if pair, _ := entry["pair"].(string); pair != "" {
		t.Fatalf("pair = %#v, want cleared empty string", entry["pair"])
	}

	plans := []strategy.GridLevelPlan{
		{Sequence: 1, Price: decimal.MustParse("100.001"), Side: strategy.SideSell},
		{Sequence: 2, Price: decimal.MustParse("100.004"), Side: strategy.SideSell},
	}
	pruned := strategy.PruneDisarmedLevels(normalized, plans)
	prunedEntries, _ := pruned.Get("disarmed_levels", nil).(map[string]any)
	if _, present := prunedEntries["100.001"]; !present {
		t.Fatalf("ambiguous-pair entry was re-armed by pruning: %#v", prunedEntries)
	}
}

func TestNormalizeDisarmedLevelsExpandsCollidingExactPlanPrice(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"100": map[string]any{"side": "sell", "pair": "120"},
		},
	})
	levels := normalizeTestLevels("100", "100.001", "120")

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected colliding exact plan price to expand to every candidate")
	}
	entries, _ := normalized.Get("disarmed_levels", nil).(map[string]any)
	for _, key := range []string{"100", "100.001"} {
		if _, present := entries[key]; !present {
			t.Fatalf("missing disarmed candidate %s: %#v", key, entries)
		}
	}

	again, changedAgain := normalizeDisarmedLevels(normalized, levels, pricePrecisionRules(2))
	if changedAgain || !sameStrategyState(normalized, again) {
		t.Fatalf("second normalization changed colliding state: changed=%v state=%#v", changedAgain, again)
	}
}

func TestNormalizeDisarmedLevelsPreservesCanonicalEntryMetadata(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"100.00":  map[string]any{"side": "sell", "pair": "90"},
			"100.001": map[string]any{"side": "buy", "pair": "110"},
		},
	})
	levels := normalizeTestLevels("90", "100.001", "100.004", "110")

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected legacy key normalization to change state")
	}
	entries, _ := normalized.Get("disarmed_levels", nil).(map[string]any)
	canonical, ok := entries["100.001"].(map[string]any)
	if !ok || canonical["side"] != "buy" || canonical["pair"] != "110" {
		t.Fatalf("canonical entry metadata = %#v, want side buy pair 110", entries["100.001"])
	}
	expanded, ok := entries["100.004"].(map[string]any)
	if !ok || expanded["side"] != "sell" || expanded["pair"] != "90" {
		t.Fatalf("expanded entry = %#v, want legacy side sell pair 90", entries["100.004"])
	}
}

func TestNormalizeLiveDisarmStateSkipsRulesLookupForCanonicalState(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"100": map[string]any{"side": "sell", "pair": "110"},
		},
	})
	active := &gridState{Levels: normalizeTestLevels("100", "110")}
	client := &parityClient{}
	rt := liveTradeRuntime(client, &fakeLiveStore{})
	bot := liveTradeBot()

	normalized := rt.normalizeLiveDisarmState(context.Background(), bot, state, active)
	if client.rulesCalls != 0 {
		t.Fatalf("rules calls = %d, want 0 for canonical disarm state", client.rulesCalls)
	}
	if !sameStrategyState(state, normalized) {
		t.Fatalf("canonical state changed: %#v", normalized)
	}
}

func TestNormalizeDisarmedLevelsLeavesUnmatchedAndMalformedEntriesUnchanged(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"disarmed_levels": map[string]any{
			"999.99": map[string]any{"side": "sell", "pair": "777.77"},
			"bad":    map[string]any{"side": "buy"},
			"weird":  "not-an-entry",
		},
	})
	levels := normalizeTestLevels("100.001", "100.004")

	normalized, changed := normalizeDisarmedLevels(state, levels, pricePrecisionRules(2))
	if changed || !sameStrategyState(state, normalized) {
		t.Fatalf("unmatched/malformed state changed: changed=%v state=%#v", changed, normalized)
	}
}

func TestNormalizedAmbiguousPairSurvivesTrailingRecenter(t *testing.T) {
	state := strategy.NewState().Merge(map[string]any{
		"initialized":       true,
		"center_price":      "100",
		"spacing_type":      "arithmetic",
		"spacing_value":     "10",
		"levels_per_side":   1,
		"trailing_distance": "1",
		"recenter_count":    0,
		"fill_count":        0,
		"disarmed_levels": map[string]any{
			"100.001": map[string]any{"side": "sell", "pair": "100.00"},
		},
	})
	normalized, changed := normalizeDisarmedLevels(state, normalizeTestLevels("100.001", "100.004"), pricePrecisionRules(2))
	if !changed {
		t.Fatal("expected ambiguous pair to change")
	}

	impl := strategy.NewTrailingGrid()
	config := strategy.Config{Key: "trailing-grid", Values: map[string]any{
		"trailing_distance": "1",
		"spacing_type":      "arithmetic",
		"spacing_value":     "10",
		"levels_per_side":   1,
		"order_quantity":    "1",
	}}
	decision, err := impl.OnTick(strategy.Input{
		Market: strategy.MarketSnapshot{Price: decimal.MustParse("102")},
		Bot:    strategy.BotSnapshot{},
		Config: config,
		State:  normalized,
	})
	if err != nil {
		t.Fatalf("trailing OnTick: %v", err)
	}
	entries, _ := decision.State.Get("disarmed_levels", nil).(map[string]any)
	if entry, ok := entries["100.001"].(map[string]any); !ok {
		t.Fatalf("ambiguous-pair entry was lost on trailing recenter: %#v", entries)
	} else if pair, _ := entry["pair"].(string); pair != "" {
		t.Fatalf("ambiguous pair = %#v, want cleared empty string", entry["pair"])
	}
}

type normalizeTestMarket struct {
	price string
}

func (m normalizeTestMarket) Last(context.Context, string, string) (decimal.Decimal, error) {
	return decimal.MustParse(m.price), nil
}

func TestLiveTickNormalizesLegacyDisarmBeforeEvaluationAndPersists(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	levels := liveDisarmGridLevels(t)
	buy, sell := levels[0], levels[len(levels)-1]
	roundedBuy, ok := roundOrderValue(buy.Price, decimal.Zero(), 2)
	if !ok {
		t.Fatal("round buy price")
	}
	roundedSell, ok := roundOrderValue(sell.Price, decimal.Zero(), 2)
	if !ok {
		t.Fatal("round sell price")
	}

	_, botID := insertLiveGridBot(t, ctx, pool,
		`{"center_price":"49326.84","levels_per_side":1,"spacing_type":"geometric","spacing_value":"0.005","order_quantity":"0.00025"}`)
	_, levelIDs := insertLiveGrid(t, ctx, pool, botID, []struct {
		sequence int
		price    string
		side     string
	}{
		{sequence: buy.Sequence, price: buy.Price.String(), side: string(buy.Side)},
		{sequence: sell.Sequence, price: sell.Price.String(), side: string(sell.Side)},
	})
	legacy := map[string]any{
		"version": 1,
		"data": map[string]any{
			"disarmed_levels": map[string]any{
				roundedSell.String(): map[string]any{"side": "sell", "pair": buy.Price.String()},
			},
		},
	}
	rawState, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE strategy_configs SET state = $2::jsonb WHERE bot_id = $1`, botID, string(rawState),
	); err != nil {
		t.Fatalf("set legacy state: %v", err)
	}

	store := &fakeLiveStore{levelIDs: levelIDs}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("1")},
		{Asset: "USDT", Free: decimal.MustParse("1000")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	trading := New(pool, normalizeTestMarket{price: "49326.84"}, nil,
		WithNow(func() time.Time { return now }),
		WithLiveTrading(true),
		WithLiveClients(func(context.Context, *Bot) (exchange.Client, error) { return client, nil }),
		WithLiveStore(store),
	)

	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}

	for _, placed := range client.placed {
		if placed.Side == exchange.SideSell && placed.Price.Equals(roundedSell) {
			t.Fatalf("disarmed sell level was re-emitted before normalization: %+v", client.placed)
		}
	}
	if len(client.placed) != 1 || client.placed[0].Side != exchange.SideBuy || !client.placed[0].Price.Equals(roundedBuy) {
		var status, desired string
		var lastError *string
		_ = pool.QueryRow(ctx, `SELECT status, desired_status, last_error FROM bots WHERE id = $1`, botID).Scan(&status, &desired, &lastError)
		var intents int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM risk_events WHERE bot_id = $1`, botID).Scan(&intents)
		var riskType, riskMessage string
		_ = pool.QueryRow(ctx, `SELECT type, message FROM risk_events WHERE bot_id = $1 ORDER BY id DESC LIMIT 1`, botID).Scan(&riskType, &riskMessage)
		t.Fatalf("placed = %+v (store %+v), want only the rounded buy level; bot=%s/%s last_error=%v risk_events=%d last=%s:%s",
			client.placed, store.placed, status, desired, lastError, intents, riskType, riskMessage)
	}

	var persistedRaw []byte
	if err := pool.QueryRow(ctx, `SELECT state FROM strategy_configs WHERE bot_id = $1`, botID).Scan(&persistedRaw); err != nil {
		t.Fatalf("read persisted state: %v", err)
	}
	var persisted struct {
		Version int `json:"version"`
		Data    struct {
			DisarmedLevels map[string]map[string]any `json:"disarmed_levels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(persistedRaw, &persisted); err != nil {
		t.Fatalf("decode persisted state: %v", err)
	}
	if _, present := persisted.Data.DisarmedLevels[sell.Price.String()]; !present {
		t.Fatalf("persisted disarm state = %#v, want canonical sell key %s", persisted.Data.DisarmedLevels, sell.Price.String())
	}
	if _, present := persisted.Data.DisarmedLevels[roundedSell.String()]; present {
		t.Fatalf("persisted state still contains rounded key %s: %#v", roundedSell.String(), persisted.Data.DisarmedLevels)
	}

	client.placed = nil
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("second tick: %v", err)
	}
	for _, placed := range client.placed {
		if placed.Side == exchange.SideSell {
			t.Fatalf("disarmed sell level was re-emitted on second tick: %+v", client.placed)
		}
	}
	var persistedAgain []byte
	if err := pool.QueryRow(ctx, `SELECT state FROM strategy_configs WHERE bot_id = $1`, botID).Scan(&persistedAgain); err != nil {
		t.Fatalf("read persisted state after second tick: %v", err)
	}
	if string(persistedAgain) != string(persistedRaw) {
		t.Fatalf("second tick changed normalized state: first=%s second=%s", persistedRaw, persistedAgain)
	}
}

func TestLiveTickDisarmsEveryCandidateForAmbiguousLegacyKey(t *testing.T) {
	pool := invalidOrderTestPool(t)
	ctx := context.Background()
	configJSON := `{"center_price":"100.0001","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"0.00002","order_quantity":"1"}`
	levels, err := strategy.BuildLevels("simple-grid", decimal.MustParse("100.0001"), strategy.SpacingArithmetic, decimal.MustParse("0.00002"), 1)
	if err != nil {
		t.Fatalf("build levels: %v", err)
	}
	buy, sell := levels[0], levels[len(levels)-1]
	if buy.Price.String() != "100.00008" || sell.Price.String() != "100.00012" {
		t.Fatalf("levels = %s/%s, want 100.00008/100.00012", buy.Price.String(), sell.Price.String())
	}

	_, botID := insertLiveGridBot(t, ctx, pool, configJSON)
	_, levelIDs := insertLiveGridParams(t, ctx, pool, botID, "100.0001", "arithmetic", "0.00002", []struct {
		sequence int
		price    string
		side     string
	}{
		{sequence: buy.Sequence, price: buy.Price.String(), side: string(buy.Side)},
		{sequence: sell.Sequence, price: sell.Price.String(), side: string(sell.Side)},
	})
	legacy := map[string]any{
		"version": 1,
		"data": map[string]any{
			"disarmed_levels": map[string]any{
				"100": map[string]any{"side": "sell", "pair": "90"},
			},
		},
	}
	rawState, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE strategy_configs SET state = $2::jsonb WHERE bot_id = $1`, botID, string(rawState),
	); err != nil {
		t.Fatalf("set legacy state: %v", err)
	}

	store := &fakeLiveStore{levelIDs: levelIDs}
	client := &parityClient{balances: []exchange.Balance{
		{Asset: "BTC", Free: decimal.MustParse("1")},
		{Asset: "USDT", Free: decimal.MustParse("1000")},
	}}
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	trading := New(pool, normalizeTestMarket{price: "100.0001"}, nil,
		WithNow(func() time.Time { return now }),
		WithLiveTrading(true),
		WithLiveClients(func(context.Context, *Bot) (exchange.Client, error) { return client, nil }),
		WithLiveStore(store),
	)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if len(client.placed) != 0 {
		t.Fatalf("ambiguous legacy key was re-emitted: %+v", client.placed)
	}

	var persistedRaw []byte
	if err := pool.QueryRow(ctx, `SELECT state FROM strategy_configs WHERE bot_id = $1`, botID).Scan(&persistedRaw); err != nil {
		t.Fatalf("read persisted state: %v", err)
	}
	var persisted struct {
		Data struct {
			DisarmedLevels map[string]map[string]any `json:"disarmed_levels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(persistedRaw, &persisted); err != nil {
		t.Fatalf("decode persisted state: %v", err)
	}
	for _, key := range []string{buy.Price.String(), sell.Price.String()} {
		if _, present := persisted.Data.DisarmedLevels[key]; !present {
			t.Fatalf("persisted disarmed levels = %#v, want candidate %s", persisted.Data.DisarmedLevels, key)
		}
	}
}
