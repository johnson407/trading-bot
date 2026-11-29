package runtime

import "context"

// StatusChange is a command-plane status write for one bot.
type StatusChange struct {
	BotID      int64
	UserID     int64
	Status     string
	PauseCause string
}

// PauseChange records a safety or command pause.
type PauseChange struct {
	BotID   int64
	Message string
	Cause   string
}

// CommandStore owns command-plane writes and reads. Tick execution never calls
// it; the runtime command handlers and pause path do.
type CommandStore interface {
	SetStatus(ctx context.Context, change StatusChange) error
	Pause(ctx context.Context, change PauseChange) error
	RecordRiskEvent(ctx context.Context, userID, botID int64, typ, severity, message string, metadata []byte) error
	RecordActivity(ctx context.Context, userID, botID int64, typ, severity, message string, metadata []byte) error
	KillSwitchBots(ctx context.Context, userID int64) ([]int64, error)
	RunningCount(ctx context.Context) (int, error)
}

// WithCommandStore injects the command-plane store.
func WithCommandStore(store CommandStore) Option {
	return func(r *Runtime) { r.commandStore = store }
}
