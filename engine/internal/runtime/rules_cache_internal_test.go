package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

type rulesStub struct {
	exchange.Client
	calls   atomic.Int32
	started chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (s *rulesStub) Rules(_ context.Context, symbol string) (exchange.Rules, error) {
	s.calls.Add(1)
	if s.started != nil {
		s.once.Do(func() { close(s.started) })
	}
	if s.gate != nil {
		<-s.gate
	}

	return exchange.Rules{Symbol: symbol}, nil
}

func TestRulesCacheReusesUntilTTLExpires(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	stub := &rulesStub{}
	client := newRulesCacheClient(stub, time.Hour, func() time.Time { return now })

	if _, err := client.Rules(context.Background(), "BTC/USDT"); err != nil {
		t.Fatalf("first rules: %v", err)
	}
	if _, err := client.Rules(context.Background(), "BTC/USDT"); err != nil {
		t.Fatalf("second rules: %v", err)
	}
	if calls := stub.calls.Load(); calls != 1 {
		t.Fatalf("rules calls = %d, want 1", calls)
	}

	now = now.Add(61 * time.Minute)
	if _, err := client.Rules(context.Background(), "BTC/USDT"); err != nil {
		t.Fatalf("expired rules: %v", err)
	}
	if calls := stub.calls.Load(); calls != 2 {
		t.Fatalf("rules calls after TTL = %d, want 2", calls)
	}
}

func TestRulesCacheIsScopedToClient(t *testing.T) {
	first := &rulesStub{}
	second := &rulesStub{}

	firstClient := newRulesCacheClient(first, time.Hour, time.Now)
	secondClient := newRulesCacheClient(second, time.Hour, time.Now)

	if _, err := firstClient.Rules(context.Background(), "BTC/USDT"); err != nil {
		t.Fatalf("first client rules: %v", err)
	}
	if _, err := secondClient.Rules(context.Background(), "BTC/USDT"); err != nil {
		t.Fatalf("second client rules: %v", err)
	}

	if calls := first.calls.Load(); calls != 1 {
		t.Fatalf("first client calls = %d, want 1", calls)
	}
	if calls := second.calls.Load(); calls != 1 {
		t.Fatalf("replacement client calls = %d, want 1 (it must refetch)", calls)
	}
}

func TestRulesCacheCoalescesConcurrentMisses(t *testing.T) {
	stub := &rulesStub{
		started: make(chan struct{}),
		gate:    make(chan struct{}),
	}
	client := newRulesCacheClient(stub, time.Hour, time.Now)

	var wait sync.WaitGroup
	wait.Add(2)

	for range 2 {
		go func() {
			defer wait.Done()

			if _, err := client.Rules(context.Background(), "BTC/USDT"); err != nil {
				t.Errorf("rules: %v", err)
			}
		}()
	}

	<-stub.started
	close(stub.gate)
	wait.Wait()

	if calls := stub.calls.Load(); calls != 1 {
		t.Fatalf("rules calls = %d, want 1", calls)
	}
}
