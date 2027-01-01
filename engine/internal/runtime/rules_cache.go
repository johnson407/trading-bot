package runtime

import (
	"context"
	"sync"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

type cachedRules struct {
	rules   exchange.Rules
	expires time.Time
	ready   chan struct{}
	err     error
}

// rulesCacheClient caches exchange rules per symbol. The wrapper is created per
// live client, so replacing the client invalidates every cached symbol.
type rulesCacheClient struct {
	client  exchange.Client
	ttl     time.Duration
	now     func() time.Time
	mu      sync.Mutex
	entries map[string]*cachedRules
}

// NewRulesCacheClient wraps a client with a per-symbol rules cache. A
// non-positive TTL falls back to one hour.
func NewRulesCacheClient(client exchange.Client, ttl time.Duration) exchange.Client {
	if ttl <= 0 {
		ttl = time.Hour
	}

	return newRulesCacheClient(client, ttl, time.Now)
}

func newRulesCacheClient(client exchange.Client, ttl time.Duration, now func() time.Time) *rulesCacheClient {
	return &rulesCacheClient{
		client:  client,
		ttl:     ttl,
		now:     now,
		entries: make(map[string]*cachedRules),
	}
}

func (c *rulesCacheClient) Exchange() string { return c.client.Exchange() }

func (c *rulesCacheClient) PlaceLimit(ctx context.Context, request exchange.PlaceRequest) (exchange.Order, error) {
	return c.client.PlaceLimit(ctx, request)
}

func (c *rulesCacheClient) Cancel(ctx context.Context, symbol, exchangeOrderID, clientOrderID string) (exchange.Order, error) {
	return c.client.Cancel(ctx, symbol, exchangeOrderID, clientOrderID)
}

func (c *rulesCacheClient) Order(ctx context.Context, symbol, exchangeOrderID string) (exchange.Order, error) {
	return c.client.Order(ctx, symbol, exchangeOrderID)
}

func (c *rulesCacheClient) OrderByClientID(ctx context.Context, symbol, clientOrderID string) (exchange.Order, error) {
	return c.client.OrderByClientID(ctx, symbol, clientOrderID)
}

func (c *rulesCacheClient) OpenOrders(ctx context.Context, symbol string) ([]exchange.Order, error) {
	return c.client.OpenOrders(ctx, symbol)
}

func (c *rulesCacheClient) OrderTrades(ctx context.Context, symbol, exchangeOrderID string) ([]exchange.Trade, error) {
	return c.client.OrderTrades(ctx, symbol, exchangeOrderID)
}

func (c *rulesCacheClient) Balances(ctx context.Context) ([]exchange.Balance, error) {
	return c.client.Balances(ctx)
}

func (c *rulesCacheClient) Rules(ctx context.Context, symbol string) (exchange.Rules, error) {
	now := c.now()

	c.mu.Lock()
	if entry, ok := c.entries[symbol]; ok {
		if entry.ready != nil {
			ready := entry.ready
			c.mu.Unlock()

			<-ready

			c.mu.Lock()
			defer c.mu.Unlock()

			return entry.rules, entry.err
		}
		if now.Before(entry.expires) {
			c.mu.Unlock()

			return entry.rules, nil
		}
	}

	entry := &cachedRules{ready: make(chan struct{})}
	c.entries[symbol] = entry
	c.mu.Unlock()

	rules, err := c.client.Rules(ctx, symbol)

	c.mu.Lock()
	entry.rules = rules
	entry.err = err
	entry.expires = now.Add(c.ttl)
	close(entry.ready)
	entry.ready = nil
	if err != nil {
		delete(c.entries, symbol)
	}
	c.mu.Unlock()

	return rules, err
}
