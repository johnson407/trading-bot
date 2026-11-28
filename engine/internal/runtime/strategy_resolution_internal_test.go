package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeStrategyResolutionUsesTheSharedCatalog(t *testing.T) {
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
		implementation, err := resolveStrategy(key)
		if err != nil {
			t.Fatalf("strategy %q did not resolve: %v", key, err)
		}
		if implementation.Key() != key {
			t.Fatalf("strategy %q resolved to %q", key, implementation.Key())
		}
	}

	if _, err := resolveStrategy("not-a-strategy"); err == nil {
		t.Fatal("unknown strategy key was accepted")
	}
}
