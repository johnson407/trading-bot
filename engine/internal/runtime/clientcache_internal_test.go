package runtime

import (
	"context"
	"testing"

	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

func TestClientCacheReusesUntilFingerprintChanges(t *testing.T) {
	fingerprint := "v1"
	builds := 0

	cache := NewClientCache(
		func(context.Context, *Bot) (string, error) { return fingerprint, nil },
		func(context.Context, *Bot) (exchange.Client, error) {
			builds++

			return &exchange.GuardedClient{}, nil
		},
	)

	bot := &Bot{ID: 42}
	first, err := cache.Client(context.Background(), bot)
	if err != nil {
		t.Fatalf("first client: %v", err)
	}

	second, err := cache.Client(context.Background(), bot)
	if err != nil {
		t.Fatalf("second client: %v", err)
	}

	if first != second {
		t.Fatal("repeat call did not return the cached client")
	}
	if builds != 1 {
		t.Fatalf("builds = %d, want 1", builds)
	}

	fingerprint = "v2"
	rotated, err := cache.Client(context.Background(), bot)
	if err != nil {
		t.Fatalf("rotated client: %v", err)
	}

	if rotated == first {
		t.Fatal("fingerprint change did not rebuild the client")
	}
	if builds != 2 {
		t.Fatalf("builds after rotation = %d, want 2", builds)
	}
}
