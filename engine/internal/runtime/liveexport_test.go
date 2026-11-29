package runtime

import "github.com/jackc/pgx/v5/pgxpool"

// SetLiveStoreFactoryForTest installs the PostgreSQL live store for pool-only
// construction in tests. The store imports this package, so in-package test
// files cannot import it directly.
func SetLiveStoreFactoryForTest(factory func(*pgxpool.Pool) LiveStore) {
	liveStoreFactoryForPool = factory
}
