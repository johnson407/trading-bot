package runtime

import "github.com/jackc/pgx/v5/pgxpool"

// testTickStoreFactory lets external tests inject the PostgreSQL store into
// benchmarks without creating an import cycle (the store imports runtime).
var testTickStoreFactory func(*pgxpool.Pool) TickStore

// SetTickStoreFactoryForTest installs the store factory used by benchmarks.
func SetTickStoreFactoryForTest(factory func(*pgxpool.Pool) TickStore) {
	testTickStoreFactory = factory
}
