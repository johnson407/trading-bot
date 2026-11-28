package backtest_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

func TestStrategyResolutionUsesTheSharedCatalog(t *testing.T) {
	path := filepath.Join("..", "..", "..", "tests", "golden", "engine", "strategies.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read strategy fixture: %v", err)
	}

	var fixture struct {
		Strategies map[string]json.RawMessage `json:"strategies"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode strategy fixture: %v", err)
	}
	if len(fixture.Strategies) == 0 {
		t.Fatal("strategy fixture has no strategies")
	}

	for key := range fixture.Strategies {
		implementation, err := strategy.NewStrategy(key)
		if err != nil {
			t.Fatalf("strategy %q did not resolve: %v", key, err)
		}
		if implementation.Key() != key {
			t.Fatalf("strategy %q resolved to %q", key, implementation.Key())
		}
	}

	if _, err := strategy.NewStrategy("not-a-strategy"); err == nil {
		t.Fatal("unknown strategy key was accepted")
	}
}
