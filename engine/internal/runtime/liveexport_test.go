package runtime

// SetLiveStoreFactoryForTest installs the PostgreSQL live store for pool-only
// construction in tests. The store imports this package, so in-package test
// files cannot import it directly.
func SetLiveStoreFactoryForTest(factory func(Database) LiveStore) {
	liveStoreFactoryForPool = factory
}
