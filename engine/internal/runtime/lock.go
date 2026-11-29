package runtime

import (
	"context"
	"sync"
)

// withBotLock runs fn under the bot's process-local mutex. Locks live on the
// Runtime so shutdown can release the map with the process instead of keeping
// entries in package state.
func (r *Runtime) withBotLock(ctx context.Context, botID int64, fn func(context.Context) error) error {
	value, _ := r.botLocks.LoadOrStore(botID, &sync.Mutex{})
	mutex := value.(*sync.Mutex)
	mutex.Lock()
	defer mutex.Unlock()

	return fn(ctx)
}

func (r *Runtime) forgetBotLock(botID int64) {
	r.botLocks.Delete(botID)
}

// runBotCommand executes a control command without waiting behind a tick. The
// command updates durable status/order rows; placement re-checks status inside
// its insert, so a pause or kill switch is effective immediately.
func runBotCommand(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// Close drops process-local bot locks. The engine drains in-flight ticks before
// calling it; bot archive reconciliation also removes individual entries.
func (r *Runtime) Close() {
	r.botLocks.Range(func(key, _ any) bool {
		r.botLocks.Delete(key)
		return true
	})
}
