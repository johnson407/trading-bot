package backtest

import (
	"strings"
	"testing"
)

func TestConfigurationFromSnapshotRejectsMissingSymbol(t *testing.T) {
	_, err := configurationFromSnapshot(Snapshot{})
	if err == nil {
		t.Fatal("expected an error for a snapshot without a symbol")
	}

	if !strings.Contains(err.Error(), "invalid symbol") {
		t.Fatalf("error = %q, want it to mention the invalid symbol", err)
	}
}

func TestConfigurationFromSnapshotRejectsMalformedSymbol(t *testing.T) {
	_, err := configurationFromSnapshot(Snapshot{
		Bot: SnapshotBot{Symbol: "BNBBTC"},
	})
	if err == nil {
		t.Fatal("expected an error for a malformed symbol")
	}
}

func TestConfigurationFromSnapshotKeepsNonUSDTSymbol(t *testing.T) {
	configuration, err := configurationFromSnapshot(Snapshot{
		Bot: SnapshotBot{Symbol: "BNB/BTC"},
	})
	if err != nil {
		t.Fatalf("configurationFromSnapshot() error = %v", err)
	}

	if configuration.Symbol != "BNB/BTC" {
		t.Fatalf("configuration.Symbol = %q, want BNB/BTC", configuration.Symbol)
	}
}
