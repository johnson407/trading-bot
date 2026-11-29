package runtime_test

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/runtime"
	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

// Pool-only runtime construction in the in-package tests cannot import the
// postgres store (it imports runtime), so the external test package installs it
// here. This keeps those tests exercising the production live SQL.
func init() {
	runtime.SetLiveStoreFactoryForTest(func(db runtime.Database) runtime.LiveStore {
		return postgres.New(db.(*pgxpool.Pool))
	})
}
