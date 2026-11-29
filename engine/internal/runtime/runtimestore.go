package runtime

import (
	"context"
	"time"
)

// ReconcileCandidate is a bot that needs desired-status, cancellation, or
// pending-flag reconciliation.
type ReconcileCandidate struct {
	ID int64
}

// StoppedBotWithOrders is a stopped bot that still has open exchange orders.
type StoppedBotWithOrders struct {
	ID     int64
	UserID int64
}

// RunningBot is the stale-tick input for a running bot.
type RunningBot struct {
	ID             int64
	LastSuccessful time.Time
	Interval       int
}

// RuntimeStore owns the scheduler and reconciliation reads that are not part of
// a single bot tick.
type RuntimeStore interface {
	DueBotIDs(ctx context.Context) ([]int64, error)
	ReconcileCandidates(ctx context.Context) ([]ReconcileCandidate, error)
	StoppedBotsWithOpenOrders(ctx context.Context) ([]StoppedBotWithOrders, error)
	RunningBots(ctx context.Context) ([]RunningBot, error)
	BotActive(ctx context.Context, botID int64) (bool, error)
}
