package runtime_test

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/runtime"
	"github.com/johnson407/trading-bot/engine/internal/store/postgres"
)

func init() {
	runtime.SetTickStoreFactoryForTest(func(pool *pgxpool.Pool) runtime.TickStore {
		return postgres.New(pool)
	})
	runtime.SetRuntimeStoreFactoryForTest(func(pool *pgxpool.Pool) runtime.RuntimeStore {
		return postgres.New(pool)
	})
}
