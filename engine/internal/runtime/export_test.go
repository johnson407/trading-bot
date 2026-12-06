package runtime

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// testTickStoreFactory lets external tests inject the PostgreSQL store into
// benchmarks without creating an import cycle (the store imports runtime).
var testTickStoreFactory func(*pgxpool.Pool) TickStore

// SetTickStoreFactoryForTest installs the store factory used by benchmarks.
func SetTickStoreFactoryForTest(factory func(*pgxpool.Pool) TickStore) {
	testTickStoreFactory = factory
}

// testRuntimeStoreFactory lets external tests inject the PostgreSQL store as
// the scheduler's RuntimeStore in benchmarks.
var testRuntimeStoreFactory func(*pgxpool.Pool) RuntimeStore

// SetRuntimeStoreFactoryForTest installs the runtime store factory used by
// scheduler benchmarks.
func SetRuntimeStoreFactoryForTest(factory func(*pgxpool.Pool) RuntimeStore) {
	testRuntimeStoreFactory = factory
}

// SchedulerPassForTest runs one scheduler pass so external tests can count the
// statements it issues.
func (r *Runtime) SchedulerPassForTest(ctx context.Context) {
	r.schedulerPass(ctx)
}

// SetAutoResumePendingForTest disables the startup-only auto-resume query so a
// statement-count assertion covers the steady-state pass.
func (r *Runtime) SetAutoResumePendingForTest(pending bool) {
	r.autoResumePending = pending
}

// PauseForTest exercises the engine's safety-pause path (not the user pause
// command) so external tests can verify non-operator cancellation behavior.
func (r *Runtime) PauseForTest(ctx context.Context, botID int64) error {
	bot, err := r.loadBot(ctx, botID)
	if err != nil {
		return err
	}

	return r.pause(ctx, nil, bot, pauseCauseRiskLimit, "Test safety pause.", "risk.test", "risk.test", "warning")
}
