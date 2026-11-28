package runtime

import (
	"context"
	"sync"

	"github.com/johnson407/trading-bot/engine/internal/exchange"
)

// ClientFingerprint identifies the credential state of a bot. It must change
// when the venue, testnet flag, or encrypted credential columns change.
type ClientFingerprint func(ctx context.Context, bot *Bot) (string, error)

// ClientBuilder builds a private exchange client for a bot.
type ClientBuilder func(ctx context.Context, bot *Bot) (exchange.Client, error)

type cachedClient struct {
	client      exchange.Client
	fingerprint string
}

// ClientCache keeps one live client per bot. The fingerprint is checked on
// every call so credential rotation rebuilds the client without a restart.
type ClientCache struct {
	mu      sync.Mutex
	entries map[int64]cachedClient
	finger  ClientFingerprint
	build   ClientBuilder
}

// NewClientCache builds a cache from a fingerprint source and a client
// constructor. Both must be non-nil.
func NewClientCache(fingerprint ClientFingerprint, build ClientBuilder) *ClientCache {
	return &ClientCache{
		entries: make(map[int64]cachedClient),
		finger:  fingerprint,
		build:   build,
	}
}

// Client returns the cached client for the bot or builds and stores a new one
// when the credential fingerprint changed.
func (c *ClientCache) Client(ctx context.Context, bot *Bot) (exchange.Client, error) {
	fingerprint, err := c.finger(ctx, bot)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if entry, ok := c.entries[bot.ID]; ok && entry.fingerprint == fingerprint {
		return entry.client, nil
	}

	client, err := c.build(ctx, bot)
	if err != nil {
		return nil, err
	}

	c.entries[bot.ID] = cachedClient{client: client, fingerprint: fingerprint}

	return client, nil
}

// Forget drops a bot's cached client. It is used by tests and by explicit
// credential rotation paths.
func (c *ClientCache) Forget(botID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.entries, botID)
}
