package runtime

import "context"

// Ticker owns the per-bot tick entry point. Scheduling, commands,
// reconciliation, and heartbeat stay on Runtime; the scheduler hands each due
// bot to the ticker so tick execution has a single boundary.
type Ticker struct {
	runtime *Runtime
}

func newTicker(runtime *Runtime) *Ticker {
	return &Ticker{runtime: runtime}
}

// TickBot serializes and evaluates one bot.
func (t *Ticker) TickBot(ctx context.Context, botID int64) error {
	return t.runtime.withBotLock(ctx, botID, func(ctx context.Context) error {
		return t.runtime.tickBot(ctx, botID)
	})
}
