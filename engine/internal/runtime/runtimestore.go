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

// ReconcileSnapshot is one scheduler pass's pre-reconcile input.
type ReconcileSnapshot struct {
	Candidates []ReconcileCandidate
}

// DispatchSnapshot is one scheduler pass's post-reconcile input: stopped bots
// that still need cancellation, running bots for the stale check, due bots,
// live bots with work to sync, and the market-feed symbol set.
type DispatchSnapshot struct {
	StoppedBots []StoppedBotWithOrders
	RunningBots []RunningBot
	DueBotIDs   []int64
	LiveBotIDs  []int64
	FeedSymbols []string
}

// SchedulerSnapshotStore is the optional consolidated scheduler read path. The
// runtime uses it when its RuntimeStore implements it and otherwise falls back
// to the per-concern RuntimeStore and LiveStore reads.
type SchedulerSnapshotStore interface {
	ReconcileSnapshot(ctx context.Context) (ReconcileSnapshot, error)
	DispatchSnapshot(ctx context.Context) (DispatchSnapshot, error)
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
