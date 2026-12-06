package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/protocol"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
)

type operatorCancelFixture struct {
	userID  int64
	botID   int64
	gridID  int64
	levelID int64
}

func seedOperatorCancelFixture(
	t *testing.T,
	pool *pgxpool.Pool,
	status string,
	reconcilePending bool,
	strategyReset bool,
) operatorCancelFixture {
	t.Helper()

	ctx := context.Background()
	suffix := time.Now().UnixNano()
	var fixture operatorCancelFixture

	if err := pool.QueryRow(ctx,
		`INSERT INTO users (name, email, password, created_at, updated_at)
		 VALUES ('Operator cancel', $1, 'x', now(), now()) RETURNING id`,
		fmt.Sprintf("operator-cancel-%d@example.test", suffix),
	).Scan(&fixture.userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, fixture.userID)
	})

	if err := pool.QueryRow(ctx,
		`INSERT INTO bots (user_id, name, exchange, symbol, strategy_key, mode, status, desired_status,
		 reconcile_pending, strategy_reset_pending, capital_allocation, quote_inventory,
		 tick_interval_seconds, settings, created_at, updated_at)
		 VALUES ($1, 'Operator cancel bot', 'binance', 'BTC/USDT', 'simple-grid', 'paper', $2, 'running',
		 $3, $4, '1000', '1000', 1, '{}'::jsonb, now(), now())
		 RETURNING id`,
		fixture.userID, status, reconcilePending, strategyReset,
	).Scan(&fixture.botID); err != nil {
		t.Fatalf("insert bot: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`INSERT INTO strategy_configs (bot_id, strategy_key, configuration, state, state_version, created_at, updated_at)
		 VALUES ($1, 'simple-grid', $2::jsonb, '{"version":1,"data":{"center_price":"100"}}'::jsonb, 1, now(), now())`,
		fixture.botID,
		`{"center_price":"100","levels_per_side":1,"spacing_type":"arithmetic","spacing_value":"10","order_quantity":"0.1"}`,
	); err != nil {
		t.Fatalf("insert strategy config: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, '100', 'arithmetic', 2, '10', 'active', now(), now()) RETURNING id`,
		fixture.botID,
	).Scan(&fixture.gridID); err != nil {
		t.Fatalf("insert grid: %v", err)
	}

	if err := pool.QueryRow(ctx,
		`INSERT INTO grid_levels (grid_id, sequence, price, side, state, operator_canceled_at, created_at, updated_at)
		 VALUES ($1, 1, '90', 'buy', 'canceled', now(), now(), now()) RETURNING id`,
		fixture.gridID,
	).Scan(&fixture.levelID); err != nil {
		t.Fatalf("insert grid level: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO grid_levels (grid_id, sequence, price, side, state, created_at, updated_at)
		 VALUES ($1, 2, '110', 'sell', 'idle', now(), now())`,
		fixture.gridID,
	); err != nil {
		t.Fatalf("insert second grid level: %v", err)
	}

	return fixture
}

func operatorMarker(t *testing.T, pool *pgxpool.Pool, levelID int64) *time.Time {
	t.Helper()

	var marker *time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT operator_canceled_at FROM grid_levels WHERE id = $1`, levelID,
	).Scan(&marker); err != nil {
		t.Fatalf("read operator marker: %v", err)
	}

	return marker
}

func botPendingFlag(t *testing.T, pool *pgxpool.Pool, botID int64, column string) bool {
	t.Helper()

	var pending bool
	if err := pool.QueryRow(context.Background(),
		fmt.Sprintf(`SELECT %s FROM bots WHERE id = $1`, column), botID,
	).Scan(&pending); err != nil {
		t.Fatalf("read %s: %v", column, err)
	}

	return pending
}

func TestReconcileClearsOperatorCanceledMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "paused", true, false)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatalf("operator marker = %v, want cleared", marker)
	}
	if botPendingFlag(t, pool, fixture.botID, "reconcile_pending") {
		t.Fatal("reconcile_pending was not cleared")
	}
}

func TestCommandStrategyResetClearsOperatorCanceledMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "paused", false, true)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandBotConfig, fixture.userID, fixture.botID, []byte(`{"strategy_reset":true}`))); err != nil {
		t.Fatalf("reset command: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatalf("operator marker = %v, want cleared", marker)
	}
	if botPendingFlag(t, pool, fixture.botID, "strategy_reset_pending") {
		t.Fatal("strategy_reset_pending was not cleared")
	}
}

func TestStartStrategyResetClearsOperatorCanceledMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "idle", false, true)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandBotStart, fixture.userID, fixture.botID, nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatalf("operator marker = %v, want cleared", marker)
	}
	if botPendingFlag(t, pool, fixture.botID, "strategy_reset_pending") {
		t.Fatal("strategy_reset_pending was not cleared")
	}
}

func TestSchedulerStrategyResetClearsOperatorCanceledMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "paused", false, true)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatalf("operator marker = %v, want cleared", marker)
	}
	if botPendingFlag(t, pool, fixture.botID, "strategy_reset_pending") {
		t.Fatal("strategy_reset_pending was not cleared")
	}
}

func TestPlainStopStartKeepsOperatorCanceledMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "running", false, false)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandBotStop, fixture.userID, fixture.botID, nil)); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker == nil {
		t.Fatal("stop cleared the operator marker")
	}
	if err := trading.Process(ctx, command(protocol.CommandBotStart, fixture.userID, fixture.botID, nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker == nil {
		t.Fatal("plain stop/start cleared the operator marker")
	}
}

func TestPaperOperatorCancelDisarmsLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "running", false, false)

	if _, err := pool.Exec(ctx,
		`UPDATE grid_levels SET state = 'open', operator_canceled_at = NULL WHERE id = $1`,
		fixture.levelID,
	); err != nil {
		t.Fatalf("open grid level: %v", err)
	}
	var orderID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO orders (bot_id, grid_id, grid_level_id, client_order_id, mode, side, type, price, quantity,
		 filled_quantity, status, requested_at, opened_at, created_at, updated_at)
		 VALUES ($1, $2, $3, 'paper-operator-cancel', 'paper', 'buy', 'limit', '90', '0.1', 0, 'open',
		 now(), now(), now(), now()) RETURNING id`,
		fixture.botID, fixture.gridID, fixture.levelID,
	).Scan(&orderID); err != nil {
		t.Fatalf("insert order: %v", err)
	}

	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)
	payload, _ := json.Marshal(map[string]any{"order_id": orderID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, fixture.userID, fixture.botID, payload)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker == nil {
		t.Fatal("operator cancel did not set the level marker")
	}
	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1`, 1, fixture.botID)
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, fixture.botID)
}

func TestLiveOperatorCancelDisarmsLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	userID, botID := seedLiveBot(t, pool, "0.1")
	fake := newFakeLive()
	trading := liveRuntime(pool, fake, true)

	startBot(t, ctx, trading, userID, botID)
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	orderID, _, _, _ := latestOrder(t, pool, botID)
	var levelID int64
	if err := pool.QueryRow(ctx,
		`SELECT grid_level_id FROM orders WHERE id = $1`, orderID,
	).Scan(&levelID); err != nil {
		t.Fatalf("read grid level: %v", err)
	}

	payload, _ := json.Marshal(map[string]any{"order_id": orderID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if marker := operatorMarker(t, pool, levelID); marker == nil {
		t.Fatal("operator cancel did not set the level marker")
	}
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, userID, botID, payload)); err != nil {
		t.Fatalf("duplicate cancel: %v", err)
	}
	if marker := operatorMarker(t, pool, levelID); marker == nil {
		t.Fatal("duplicate cancel cleared the level marker")
	}
	if err := trading.TickBot(ctx, botID); err != nil {
		t.Fatalf("tick after cancel: %v", err)
	}
	if len(fake.placed) != 1 {
		t.Fatalf("placed = %d, want no replacement after cancel", len(fake.placed))
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1`, 1, botID)
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, botID)
}

func preparePaperNonOperatorFixture(t *testing.T, pool *pgxpool.Pool, status, desired string) operatorCancelFixture {
	t.Helper()

	fixture := seedOperatorCancelFixture(t, pool, status, false, false)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE bots SET desired_status = $2 WHERE id = $1`, fixture.botID, desired); err != nil {
		t.Fatalf("set desired status: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`UPDATE grid_levels SET state = 'canceled', operator_canceled_at = NULL WHERE id = $1`,
		fixture.levelID,
	); err != nil {
		t.Fatalf("reset grid level: %v", err)
	}

	return fixture
}

func insertPaperOpenBuy(t *testing.T, pool *pgxpool.Pool, fixture operatorCancelFixture) {
	t.Helper()

	if _, err := pool.Exec(context.Background(),
		`INSERT INTO orders (bot_id, grid_id, grid_level_id, client_order_id, mode, side, type, price, quantity,
		 filled_quantity, status, requested_at, opened_at, created_at, updated_at)
		 VALUES ($1, $2, $3, 'paper-non-operator', 'paper', 'buy', 'limit', '90', '0.1', 0, 'open',
		 now(), now(), now(), now())`,
		fixture.botID, fixture.gridID, fixture.levelID,
	); err != nil {
		t.Fatalf("insert open order: %v", err)
	}
}

func startPaperForTest(t *testing.T, pool *pgxpool.Pool, trading *runtime.Runtime, fixture operatorCancelFixture) {
	t.Helper()

	if _, err := pool.Exec(context.Background(), `UPDATE bots SET desired_status = 'running' WHERE id = $1`, fixture.botID); err != nil {
		t.Fatalf("set desired running: %v", err)
	}
	if err := trading.Process(context.Background(), command(protocol.CommandBotStart, fixture.userID, fixture.botID, nil)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := trading.TickBot(context.Background(), fixture.botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='90'`, 1, fixture.botID)
}

func TestSafetyPauseRestartReplacesNonOperatorCanceledLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := preparePaperNonOperatorFixture(t, pool, "running", "running")
	insertPaperOpenBuy(t, pool, fixture)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.PauseForTest(ctx, fixture.botID); err != nil {
		t.Fatalf("safety pause: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatal("safety pause set the operator marker")
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, fixture.botID)

	startPaperForTest(t, pool, trading, fixture)
}

func TestStopStartReplacesNonOperatorCanceledLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := preparePaperNonOperatorFixture(t, pool, "running", "running")
	insertPaperOpenBuy(t, pool, fixture)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandBotStop, fixture.userID, fixture.botID, nil)); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatal("stop set the operator marker")
	}

	startPaperForTest(t, pool, trading, fixture)
}

func TestKillSwitchRestartReplacesNonOperatorCanceledLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := preparePaperNonOperatorFixture(t, pool, "running", "paused")
	insertPaperOpenBuy(t, pool, fixture)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandKillSwitch, fixture.userID, 0, nil)); err != nil {
		t.Fatalf("kill switch: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatal("kill switch set the operator marker")
	}

	startPaperForTest(t, pool, trading, fixture)
}

func TestCapitalReconcileReplacesNonOperatorCanceledLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := preparePaperNonOperatorFixture(t, pool, "running", "running")
	insertPaperOpenBuy(t, pool, fixture)
	if _, err := pool.Exec(ctx, `UPDATE bots SET reconcile_pending = true WHERE id = $1`, fixture.botID); err != nil {
		t.Fatalf("set reconcile pending: %v", err)
	}
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	if err := trading.Process(ctx, command(protocol.CommandBotConfig, fixture.userID, fixture.botID, []byte(`{"strategy_reset":true,"reconcile":true}`))); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatal("reconcile set the operator marker")
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, fixture.botID)

	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='90'`, 1, fixture.botID)
}

func TestStaleAutoResumeReplacesNonOperatorCanceledLevel(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := preparePaperNonOperatorFixture(t, pool, "paused", "running")
	if _, err := pool.Exec(ctx,
		`UPDATE bots
		    SET pause_reason = 'stale_tick', pause_reason_recorded_at = updated_at,
		        last_successful_tick_at = now() - interval '10 minutes'
		  WHERE id = $1`, fixture.botID,
	); err != nil {
		t.Fatalf("mark stale pause: %v", err)
	}
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)
	trading.SetAutoResumePendingForTest(true)

	if err := trading.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM bots WHERE id = $1`, fixture.botID).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "running" {
		t.Fatalf("status = %s, want auto-resumed running", status)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatal("auto-resume set the operator marker")
	}
	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("tick: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='90'`, 1, fixture.botID)
}

func TestOperatorCanceledTakeProfitStaysUnplaced(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "running", false, false)
	if _, err := pool.Exec(ctx,
		`UPDATE grid_levels SET state = 'idle', operator_canceled_at = NULL WHERE grid_id = $1`,
		fixture.gridID,
	); err != nil {
		t.Fatalf("reset grid levels: %v", err)
	}
	market := &fixedMarket{price: "100"}
	trading := runtime.New(pool, market, nil)

	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("first tick: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='90'`, 1, fixture.botID)

	time.Sleep(1100 * time.Millisecond)
	market.price = "80"
	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("fill tick: %v", err)
	}
	var sellOrderID, sellLevelID int64
	var baseInventory string
	if err := pool.QueryRow(ctx, `SELECT base_inventory::text FROM bots WHERE id = $1`, fixture.botID).Scan(&baseInventory); err != nil {
		t.Fatalf("read base inventory: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`SELECT id, grid_level_id FROM orders WHERE bot_id=$1 AND status='open' AND price='110' ORDER BY id DESC LIMIT 1`,
		fixture.botID,
	).Scan(&sellOrderID, &sellLevelID); err != nil {
		t.Fatalf("read take-profit sell: %v", err)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='110'`, 1, fixture.botID)

	payload, _ := json.Marshal(map[string]any{"order_id": sellOrderID})
	if err := trading.Process(ctx, command(protocol.CommandOrderCancel, fixture.userID, fixture.botID, payload)); err != nil {
		t.Fatalf("cancel take-profit sell: %v", err)
	}
	if marker := operatorMarker(t, pool, sellLevelID); marker == nil {
		t.Fatal("take-profit cancellation did not set the level marker")
	}
	if err := trading.TickBot(ctx, fixture.botID); err != nil {
		t.Fatalf("post-cancel tick: %v", err)
	}

	var baseAfter string
	if err := pool.QueryRow(ctx, `SELECT base_inventory::text FROM bots WHERE id = $1`, fixture.botID).Scan(&baseAfter); err != nil {
		t.Fatalf("read base inventory after cancel: %v", err)
	}
	if baseAfter != baseInventory {
		t.Fatalf("base inventory changed from %s to %s after cancel", baseInventory, baseAfter)
	}
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status IN ('pending','open','partially_filled')`, 0, fixture.botID)
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='110'`, 0, fixture.botID)
	assertCount(t, pool, `SELECT COUNT(*) FROM orders WHERE bot_id=$1 AND status='open' AND price='90'`, 0, fixture.botID)
}

func TestStrategyResetCannotClearAnotherUsersMarker(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "paused", false, true)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	payload, _ := json.Marshal(map[string]any{"strategy_reset": true})
	if err := trading.Process(ctx, command(protocol.CommandBotConfig, fixture.userID+1, fixture.botID, payload)); err != nil {
		t.Fatalf("mismatched reset command: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker == nil {
		t.Fatal("another user's reset cleared the operator marker")
	}
	if !botPendingFlag(t, pool, fixture.botID, "strategy_reset_pending") {
		t.Fatal("another user's reset cleared the pending flag")
	}
}

func TestOperatorMarkerClearFailureLeavesPendingFlag(t *testing.T) {
	pool := liveTestPool(t)
	ctx := context.Background()
	fixture := seedOperatorCancelFixture(t, pool, "paused", false, true)
	trading := runtime.New(pool, &fixedMarket{price: "100"}, nil)

	statements := []string{
		`DROP TRIGGER IF EXISTS fail_operator_clear_trg ON grid_levels`,
		`DROP FUNCTION IF EXISTS fail_operator_clear_fn()`,
		`CREATE FUNCTION fail_operator_clear_fn() RETURNS trigger AS $$
		BEGIN
			IF OLD.operator_canceled_at IS NOT NULL AND NEW.operator_canceled_at IS NULL THEN
				RAISE EXCEPTION 'forced operator marker clear failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`CREATE TRIGGER fail_operator_clear_trg
			BEFORE UPDATE ON grid_levels
			FOR EACH ROW EXECUTE FUNCTION fail_operator_clear_fn()`,
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("install failure trigger: %v", err)
		}
	}
	t.Cleanup(func() {
		for _, statement := range []string{
			`DROP TRIGGER IF EXISTS fail_operator_clear_trg ON grid_levels`,
			`DROP FUNCTION IF EXISTS fail_operator_clear_fn()`,
		} {
			_, _ = pool.Exec(context.Background(), statement)
		}
	})

	payload, _ := json.Marshal(map[string]any{"strategy_reset": true})
	if err := trading.Process(ctx, command(protocol.CommandBotConfig, fixture.userID, fixture.botID, payload)); err == nil {
		t.Fatal("reset command: expected the marker clear to fail")
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker == nil {
		t.Fatal("operator marker was cleared despite the injected failure")
	}
	if !botPendingFlag(t, pool, fixture.botID, "strategy_reset_pending") {
		t.Fatal("strategy_reset_pending was cleared despite the marker clear failure")
	}

	for _, statement := range []string{
		`DROP TRIGGER fail_operator_clear_trg ON grid_levels`,
		`DROP FUNCTION fail_operator_clear_fn()`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("remove failure trigger: %v", err)
		}
	}
	if err := trading.Process(ctx, command(protocol.CommandBotConfig, fixture.userID, fixture.botID, payload)); err != nil {
		t.Fatalf("retry reset command: %v", err)
	}
	if marker := operatorMarker(t, pool, fixture.levelID); marker != nil {
		t.Fatalf("operator marker = %v after retry, want cleared", marker)
	}
}
