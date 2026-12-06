// Package postgres implements the runtime persistence interfaces with
// PostgreSQL. It is the only package that owns a pgx pool on behalf of the
// runtime.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
)

const (
	defaultMaxOpenOrders       = 20
	defaultMaxPositionNotional = "1000"
	defaultDailyLossLimit      = "100"
)

// Store reads and writes runtime aggregates.
type Store struct {
	pool       *pgxpool.Pool
	commitHook func() error
}

// New creates a store backed by pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// LoadTick returns the complete state needed for one tick in a single
// repeatable-read transaction.
func (s *Store) LoadTick(ctx context.Context, botID int64) (runtime.TickSnapshot, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return runtime.TickSnapshot{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var snapshot runtime.TickSnapshot
	bot, strategyConfig, err := loadBot(ctx, tx, botID)
	if err != nil {
		return runtime.TickSnapshot{}, err
	}
	snapshot.Bot = bot
	snapshot.Settings = bot.Settings
	snapshot.StrategyConfig = strategyConfig

	grid, err := loadGrid(ctx, tx, botID)
	if err != nil {
		return runtime.TickSnapshot{}, err
	}
	snapshot.Grid = grid

	orders, err := loadOpenOrders(ctx, tx, botID)
	if err != nil {
		return runtime.TickSnapshot{}, err
	}
	snapshot.OpenOrders = orders

	limits, accountRisk, err := loadRisk(ctx, tx, botID, bot.UserID)
	if err != nil {
		return runtime.TickSnapshot{}, err
	}
	snapshot.RiskLimits = limits
	snapshot.AccountRisk = accountRisk

	if err := tx.Commit(ctx); err != nil {
		return runtime.TickSnapshot{}, err
	}

	return snapshot, nil
}

func loadBot(ctx context.Context, tx pgx.Tx, botID int64) (runtime.Bot, runtime.StrategyConfig, error) {
	var bot runtime.Bot
	var settingsRaw []byte
	var capital, base, quote, average, realized, fees, feeRate string
	var strategyKey *string
	var configuration, state []byte
	var stateVersion *int

	err := tx.QueryRow(ctx, `
		SELECT bots.id, bots.user_id, bots.name, bots.mode, bots.status, bots.desired_status,
		       kill_switch_requested_at, strategy_reset_pending,
		       bots.cancel_retry_requested, bots.reconcile_pending, bots.exchange, bots.symbol,
		       bots.strategy_key, bots.capital_allocation::text, bots.base_inventory::text,
		       quote_inventory::text, average_entry_price::text,
		       realized_pnl::text, fees_paid::text, fee_rate::text,
		       tick_interval_seconds, last_tick_at, last_successful_tick_at,
		       last_error, settings, stop_loss_percent::text,
		       take_profit_percent::text, range_low::text, range_high::text,
		       sc.strategy_key, sc.configuration, sc.state, sc.state_version
		  FROM bots
		  LEFT JOIN strategy_configs sc ON sc.bot_id = bots.id
		 WHERE bots.id = $1 AND bots.deleted_at IS NULL`,
		botID,
	).Scan(
		&bot.ID, &bot.UserID, &bot.Name, &bot.Mode, &bot.Status,
		&bot.DesiredStatus, &bot.KillSwitchAt, &bot.StrategyReset,
		&bot.CancelRetry, &bot.ReconcilePending, &bot.Exchange, &bot.Symbol,
		&bot.StrategyKey, &capital, &base, &quote, &average, &realized,
		&fees, &feeRate, &bot.TickInterval, &bot.LastTickAt,
		&bot.LastSuccessfulAt, &bot.LastError, &settingsRaw,
		&bot.StopLossPercent, &bot.TakeProfitPercent, &bot.RangeLow,
		&bot.RangeHigh, &strategyKey, &configuration, &state, &stateVersion,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return runtime.Bot{}, runtime.StrategyConfig{}, runtime.ErrTickNotFound
	}
	if err != nil {
		return runtime.Bot{}, runtime.StrategyConfig{}, err
	}

	bot.Capital = parseDecimal(capital)
	bot.Base = parseDecimal(base)
	bot.Quote = parseDecimal(quote)
	bot.AverageEntry = parseDecimal(average)
	bot.Realized = parseDecimal(realized)
	bot.Fees = parseDecimal(fees)
	bot.FeeRate = parseDecimal(feeRate)
	bot.Settings = map[string]any{}
	if len(settingsRaw) > 0 {
		_ = json.Unmarshal(settingsRaw, &bot.Settings)
	}

	config := runtime.StrategyConfig{Key: bot.StrategyKey}
	if strategyKey != nil {
		config.Key = *strategyKey
		config.Configuration = configuration
		config.State = state
		if stateVersion != nil {
			config.StateVersion = *stateVersion
		}
	}

	return bot, config, nil
}

func loadStrategyConfig(ctx context.Context, tx pgx.Tx, botID int64, fallbackKey string) (runtime.StrategyConfig, error) {
	var config runtime.StrategyConfig
	var configuration, state []byte

	err := tx.QueryRow(ctx, `
		SELECT strategy_key, configuration, state, state_version
		  FROM strategy_configs
		 WHERE bot_id = $1`,
		botID,
	).Scan(&config.Key, &configuration, &state, &config.StateVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return runtime.StrategyConfig{Key: fallbackKey}, nil
	}
	if err != nil {
		return runtime.StrategyConfig{}, err
	}

	config.Configuration = configuration
	config.State = state

	return config, nil
}

func loadGrid(ctx context.Context, tx pgx.Tx, botID int64) (*runtime.GridState, error) {
	var grid runtime.GridState
	var center, spacingValue string
	var levelsRaw []byte

	err := tx.QueryRow(ctx, `
		SELECT g.id, g.center_price::text, g.spacing_type, g.spacing_value::text,
		       g.level_count,
		       COALESCE(jsonb_agg(jsonb_build_object(
		           'sequence', l.sequence,
		           'price', l.price::text,
		           'side', l.side,
		           'state', l.state,
		           'operator_canceled', l.operator_canceled_at IS NOT NULL
		       ) ORDER BY l.sequence) FILTER (WHERE l.id IS NOT NULL), '[]'::jsonb)
		  FROM grids g
		  LEFT JOIN grid_levels l ON l.grid_id = g.id
		 WHERE g.bot_id = $1 AND g.status = 'active'
		 GROUP BY g.id
		 ORDER BY g.id DESC
		 LIMIT 1`,
		botID,
	).Scan(&grid.ID, &center, &grid.Spacing, &spacingValue, &grid.LevelCount, &levelsRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	grid.Center = parseDecimal(center)
	grid.SpacingVal = parseDecimal(spacingValue)

	var stored []struct {
		Sequence         int    `json:"sequence"`
		Price            string `json:"price"`
		Side             string `json:"side"`
		State            string `json:"state"`
		OperatorCanceled bool   `json:"operator_canceled"`
	}
	if err := json.Unmarshal(levelsRaw, &stored); err != nil {
		return nil, err
	}
	for _, level := range stored {
		grid.Levels = append(grid.Levels, runtime.GridLevel{
			Sequence:         level.Sequence,
			Price:            parseDecimal(level.Price),
			Side:             runtime.Side(level.Side),
			State:            runtime.LevelState(level.State),
			OperatorCanceled: level.OperatorCanceled,
		})
	}

	return &grid, nil
}
func loadOpenOrders(ctx context.Context, tx pgx.Tx, botID int64) ([]runtime.Order, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.id, o.client_order_id, COALESCE(o.exchange_order_id, ''),
		       o.side, o.price::text, o.quantity::text, o.filled_quantity::text,
		       o.status, o.grid_id, o.grid_level_id, gl.sequence, o.opened_at
		  FROM orders o
		  LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
		 WHERE o.bot_id = $1
		   AND o.status IN ('pending', 'open', 'partially_filled')
		 ORDER BY o.id`,
		botID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var orders []runtime.Order
	for rows.Next() {
		var order runtime.Order
		var price, quantity, filled string
		if err := rows.Scan(
			&order.ID, &order.ClientOrderID, &order.ExchangeOrderID,
			&order.Side, &price, &quantity, &filled, &order.Status,
			&order.GridID, &order.GridLevelID, &order.Sequence,
			&order.OpenedAt,
		); err != nil {
			return nil, err
		}
		order.Price = parseDecimal(price)
		order.Quantity = parseDecimal(quantity)
		order.FilledQuantity = parseDecimal(filled)
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return orders, nil
}

func loadRisk(ctx context.Context, tx pgx.Tx, botID, userID int64) (runtime.RiskLimits, runtime.AccountRisk, error) {
	limits := runtime.RiskLimits{
		MaxOpenOrders:       defaultMaxOpenOrders,
		MaxPositionNotional: decimal.MustParse(defaultMaxPositionNotional),
		DailyLossLimit:      decimal.MustParse(defaultDailyLossLimit),
	}
	var account runtime.AccountRisk

	var botOpen, userOpen *int
	var botNotional, botDaily, userNotional, userDaily, dayStartRealized *string
	var dayStart *time.Time
	err := tx.QueryRow(ctx, `
		SELECT
		 (SELECT max_open_orders FROM risk_limits WHERE bot_id = $1 ORDER BY id DESC LIMIT 1),
		 (SELECT max_position_notional::text FROM risk_limits WHERE bot_id = $1 ORDER BY id DESC LIMIT 1),
		 (SELECT daily_loss_limit::text FROM risk_limits WHERE bot_id = $1 ORDER BY id DESC LIMIT 1),
		 (SELECT max_open_orders FROM risk_limits WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL ORDER BY id DESC LIMIT 1),
		 (SELECT max_position_notional::text FROM risk_limits WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL ORDER BY id DESC LIMIT 1),
		 (SELECT daily_loss_limit::text FROM risk_limits WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL ORDER BY id DESC LIMIT 1),
		 (SELECT day_start FROM risk_limits WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL ORDER BY id DESC LIMIT 1),
		 (SELECT day_start_realized_pnl::text FROM risk_limits WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL ORDER BY id DESC LIMIT 1)`,
		botID, userID,
	).Scan(&botOpen, &botNotional, &botDaily, &userOpen, &userNotional, &userDaily, &dayStart, &dayStartRealized)
	if err != nil {
		return runtime.RiskLimits{}, runtime.AccountRisk{}, err
	}

	if botOpen != nil {
		limits.MaxOpenOrders = *botOpen
	}
	if botNotional != nil {
		limits.MaxPositionNotional = parseDecimal(*botNotional)
	}
	if botDaily != nil {
		limits.DailyLossLimit = parseDecimal(*botDaily)
	}
	if botOpen == nil && userOpen != nil {
		limits.MaxOpenOrders = *userOpen
	}
	if botNotional == nil && userNotional != nil {
		limits.MaxPositionNotional = parseDecimal(*userNotional)
	}
	if botDaily == nil && userDaily != nil {
		limits.DailyLossLimit = parseDecimal(*userDaily)
	}
	if userDaily != nil {
		account.DailyLossLimit = parseDecimal(*userDaily)
	}
	if dayStart != nil {
		account.DayStart = *dayStart
	}
	if dayStartRealized != nil {
		account.DayStartRealizedPnL = parseDecimal(*dayStartRealized)
	}

	return limits, account, nil
}
func parseDecimal(raw string) decimal.Decimal {
	value, err := decimal.Parse(raw)
	if err != nil {
		return decimal.Zero()
	}

	return value
}

// CommitTick applies every write produced by one tick in a single transaction.
func (s *Store) CommitTick(ctx context.Context, botID int64, change runtime.TickChange) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID int64
	if err := tx.QueryRow(ctx,
		`SELECT user_id FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		botID,
	).Scan(&userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return runtime.ErrTickNotFound
		}
		return err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE bots SET
		   last_tick_at = COALESCE($2, last_tick_at),
		   last_successful_tick_at = COALESCE($3, last_successful_tick_at),
		   last_error = COALESCE($4, last_error),
		   updated_at = now()
		 WHERE id = $1`,
		botID, change.BotTimes.LastTickAt, change.BotTimes.LastSuccessfulAt, change.BotTimes.LastError,
	); err != nil {
		return err
	}

	if change.Settings != nil {
		if _, err := tx.Exec(ctx,
			`UPDATE bots SET settings = $2::jsonb, updated_at = now() WHERE id = $1`,
			botID, string(*change.Settings),
		); err != nil {
			return err
		}
	}

	if change.StrategyState != nil {
		if _, err := tx.Exec(ctx,
			`UPDATE strategy_configs
			    SET state = $2::jsonb, state_version = state_version + 1, updated_at = now()
			  WHERE bot_id = $1`,
			botID, string(change.StrategyState),
		); err != nil {
			return err
		}
	}

	if change.Inventory != nil {
		if _, err := tx.Exec(ctx,
			`UPDATE bots SET base_inventory = $2, quote_inventory = $3,
			        average_entry_price = $4, realized_pnl = $5, fees_paid = $6, updated_at = now()
			  WHERE id = $1`,
			botID, change.Inventory.Base.String(), change.Inventory.Quote.String(),
			change.Inventory.AverageEntry.String(), change.Inventory.RealizedPnL.String(),
			change.Inventory.Fees.String(),
		); err != nil {
			return err
		}
	}

	for _, fill := range change.Fills {
		var orderID int64
		if err := tx.QueryRow(ctx,
			`SELECT id FROM orders WHERE bot_id = $1 AND client_order_id = $2`,
			botID, fill.ClientOrderID,
		).Scan(&orderID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}

		exchangeFillID := fill.ClientOrderID
		var fillID int64
		err := tx.QueryRow(ctx,
			`INSERT INTO fills (bot_id, order_id, exchange, exchange_fill_id, side, price, quantity, fee, fee_currency, filled_at, created_at, updated_at)
			 VALUES ($1, $2, 'paper', $3, $4, $5, $6, $7, $8, now(), now(), now())
			 ON CONFLICT (exchange, exchange_fill_id) DO NOTHING
			 RETURNING id`,
			botID, orderID, exchangeFillID, string(fill.Side), fill.Price.String(),
			fill.Quantity.String(), fill.Fee.String(), fill.FeeCurrency,
		).Scan(&fillID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}

		if _, err := tx.Exec(ctx,
			`UPDATE orders SET status = 'filled', filled_quantity = quantity, closed_at = now(), updated_at = now()
			  WHERE id = $1 AND status IN ('open','partially_filled')`,
			orderID,
		); err != nil {
			return err
		}

		for _, entry := range change.Ledger {
			if entry.FillClientOrderID != fill.ClientOrderID {
				continue
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO inventory_ledger_entries
				 (bot_id, fill_id, side, quantity, price, base_delta, quote_delta, base_balance, quote_balance, average_entry_price, realized_pnl, created_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now())`,
				botID, fillID, entry.Side, entry.Quantity.String(), entry.Price.String(),
				entry.BaseDelta.String(), entry.QuoteDelta.String(), entry.BaseBalance.String(),
				entry.QuoteBalance.String(), entry.AverageEntry.String(), entry.RealizedPnL.String(),
			); err != nil {
				return err
			}
		}
	}

	for _, order := range change.Orders {
		closedAt := order.ClosedAt
		if _, err := tx.Exec(ctx,
			`UPDATE orders SET
			   exchange_order_id = CASE WHEN $2::text = '' THEN exchange_order_id ELSE $2::text END,
			   status = $3, filled_quantity = $4, closed_at = $5, updated_at = now()
			 WHERE bot_id = $1 AND client_order_id = $6`,
			botID, order.ExchangeOrderID, order.Status, order.FilledQuantity.String(), closedAt, order.ClientOrderID,
		); err != nil {
			return err
		}
	}

	if change.Grid != nil {
		if change.Grid.Replace != nil {
			if _, err := tx.Exec(ctx,
				`UPDATE orders SET status = 'canceled', closed_at = now(), updated_at = now()
				  WHERE bot_id = $1 AND status IN ('pending','open','partially_filled')`,
				botID,
			); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`UPDATE grid_levels SET state = 'canceled', updated_at = now()
				  WHERE grid_id = $1 AND state IN ('idle','open')`,
				change.Grid.Replace.ID,
			); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`UPDATE grids SET status = 'replaced', updated_at = now() WHERE id = $1`,
				change.Grid.Replace.ID,
			); err != nil {
				return err
			}
		}

		if change.Grid.Create != nil {
			grid := change.Grid.Create
			var gridID int64
			if err := tx.QueryRow(ctx,
				`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
				 VALUES ($1, $2, $3, $4, $5, 'active', now(), now()) RETURNING id`,
				botID, grid.Center.String(), grid.Spacing, grid.LevelCount, grid.SpacingVal.String(),
			).Scan(&gridID); err != nil {
				return err
			}
			for _, level := range grid.Levels {
				if _, err := tx.Exec(ctx,
					`INSERT INTO grid_levels (grid_id, sequence, price, side, state, created_at, updated_at)
					 VALUES ($1, $2, $3, $4, $5, now(), now())`,
					gridID, level.Sequence, level.Price.String(), string(level.Side), string(level.State),
				); err != nil {
					return err
				}
			}
		}

		for _, level := range change.Grid.LevelStates {
			if _, err := tx.Exec(ctx,
				`UPDATE grid_levels SET state = $2, updated_at = now()
				  WHERE grid_id = (SELECT id FROM grids WHERE bot_id = $1 AND status = 'active' ORDER BY id DESC LIMIT 1)
				    AND sequence = $3 AND state IN ('idle','open')`,
				botID, string(level.State), level.Sequence,
			); err != nil {
				return err
			}
		}

		if change.Grid.Stop {
			if _, err := tx.Exec(ctx,
				`UPDATE grids SET status = 'stopped', updated_at = now()
				  WHERE bot_id = $1 AND status = 'active'`,
				botID,
			); err != nil {
				return err
			}
		}
	}

	for _, limit := range change.RiskLimits {
		if limit.Scope == "bot" {
			if _, err := tx.Exec(ctx,
				`UPDATE risk_limits SET day_start = $2, day_start_realized_pnl = $3, updated_at = now()
				  WHERE bot_id = $1 AND scope = 'bot'`,
				botID, limit.DayStart, limit.DayStartRealizedPnL.String(),
			); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE risk_limits SET day_start = $2, day_start_realized_pnl = $3, updated_at = now()
			  WHERE user_id = $1 AND scope = 'user' AND bot_id IS NULL`,
			userID, limit.DayStart, limit.DayStartRealizedPnL.String(),
		); err != nil {
			return err
		}
	}

	for _, event := range change.Activity {
		encoded, _ := json.Marshal(event.Metadata)
		if _, err := tx.Exec(ctx,
			`INSERT INTO activity_logs (user_id, bot_id, type, severity, message, context, created_at)
			 VALUES ($1, $2, $3, 'info', $4, $5::jsonb, $6)`,
			userID, botID, event.Type, event.Message, string(encoded), event.CreatedAt,
		); err != nil {
			return err
		}
	}

	for _, event := range change.RiskEvents {
		encoded, _ := json.Marshal(event.Metadata)
		if _, err := tx.Exec(ctx,
			`INSERT INTO risk_events (user_id, bot_id, type, severity, message, context, created_at)
			 VALUES ($1, $2, $3, 'warning', $4, $5::jsonb, $6)`,
			userID, botID, event.Type, event.Message, string(encoded), event.CreatedAt,
		); err != nil {
			return err
		}
	}

	if s.commitHook != nil {
		if err := s.commitHook(); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// DueBotIDs returns running bots whose stored tick interval has elapsed.
func (s *Store) DueBotIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id FROM bots
		 WHERE deleted_at IS NULL
		   AND status = 'running'
		   AND (last_tick_at IS NULL OR last_tick_at <= now() - make_interval(secs => GREATEST(tick_interval_seconds, 1)))
		 ORDER BY id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

// ReconcileCandidates returns bots with desired-status drift or pending work.
func (s *Store) ReconcileCandidates(ctx context.Context) ([]runtime.ReconcileCandidate, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id FROM bots
		 WHERE deleted_at IS NULL
		   AND ((status = 'running' AND desired_status IN ('paused','stopped'))
		    OR (status = 'paused' AND desired_status = 'stopped')
		    OR (status = 'stopped' AND desired_status = 'running')
		    OR (status = 'idle' AND desired_status = 'running')
		    OR kill_switch_requested_at IS NOT NULL
		    OR cancel_retry_requested = true
		    OR strategy_reset_pending = true
		    OR reconcile_pending = true)
		 ORDER BY id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []runtime.ReconcileCandidate
	for rows.Next() {
		var candidate runtime.ReconcileCandidate
		if err := rows.Scan(&candidate.ID); err != nil {
			return nil, err
		}
		ids = append(ids, candidate)
	}

	return ids, rows.Err()
}

// StoppedBotsWithOpenOrders returns stopped bots that still need cancellation.
func (s *Store) StoppedBotsWithOpenOrders(ctx context.Context) ([]runtime.StoppedBotWithOrders, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT DISTINCT b.id, b.user_id FROM bots b JOIN orders o ON o.bot_id = b.id
		 WHERE b.deleted_at IS NULL AND b.status = 'stopped' AND o.status IN ('pending','open','partially_filled')
		 ORDER BY b.id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var bots []runtime.StoppedBotWithOrders
	for rows.Next() {
		var bot runtime.StoppedBotWithOrders
		if err := rows.Scan(&bot.ID, &bot.UserID); err != nil {
			return nil, err
		}
		bots = append(bots, bot)
	}

	return bots, rows.Err()
}

// RunningBots returns the stale-tick inputs for running bots.
func (s *Store) RunningBots(ctx context.Context) ([]runtime.RunningBot, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, COALESCE(last_successful_tick_at, last_tick_at, created_at), tick_interval_seconds
		 FROM bots
		 WHERE deleted_at IS NULL AND status = 'running'
		 ORDER BY id`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var bots []runtime.RunningBot
	for rows.Next() {
		var bot runtime.RunningBot
		if err := rows.Scan(&bot.ID, &bot.LastSuccessful, &bot.Interval); err != nil {
			return nil, err
		}
		bots = append(bots, bot)
	}

	return bots, rows.Err()
}

// ReconcileSnapshot returns the pre-reconcile scheduler input in one statement.
func (s *Store) ReconcileSnapshot(ctx context.Context) (runtime.ReconcileSnapshot, error) {
	var encoded []byte
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM bots
		 WHERE deleted_at IS NULL
		   AND ((status = 'running' AND desired_status IN ('paused','stopped'))
		    OR (status = 'paused' AND desired_status = 'stopped')
		    OR (status = 'stopped' AND desired_status = 'running')
		    OR (status = 'idle' AND desired_status = 'running')
		    OR kill_switch_requested_at IS NOT NULL
		    OR cancel_retry_requested = true
		    OR strategy_reset_pending = true
		    OR reconcile_pending = true)`,
	).Scan(&encoded)
	if err != nil {
		return runtime.ReconcileSnapshot{}, fmt.Errorf("load reconcile snapshot: %w", err)
	}

	var ids []int64
	if err := json.Unmarshal(encoded, &ids); err != nil {
		return runtime.ReconcileSnapshot{}, fmt.Errorf("decode reconcile snapshot ids: %w", err)
	}
	candidates := make([]runtime.ReconcileCandidate, len(ids))
	for index, id := range ids {
		candidates[index] = runtime.ReconcileCandidate{ID: id}
	}

	return runtime.ReconcileSnapshot{Candidates: candidates}, nil
}

// DispatchSnapshot returns the post-reconcile scheduler input in one statement:
// cancellation retries, stale inputs, due bots, live discovery, and feed
// symbols.
func (s *Store) DispatchSnapshot(ctx context.Context) (runtime.DispatchSnapshot, error) {
	type stoppedBot struct {
		ID     int64 `json:"id"`
		UserID int64 `json:"user_id"`
	}
	type runningBot struct {
		ID                 int64 `json:"id"`
		LastSuccessfulUnix int64 `json:"last_successful_unix"`
		Interval           int   `json:"interval"`
	}

	var stoppedJSON, runningJSON, dueJSON, liveJSON, symbolsJSON []byte
	err := s.pool.QueryRow(ctx,
		`WITH stopped AS (
		   SELECT DISTINCT b.id, b.user_id FROM bots b JOIN orders o ON o.bot_id = b.id
		   WHERE b.deleted_at IS NULL AND b.status = 'stopped'
		     AND o.status IN ('pending','open','partially_filled')
		 ), running AS (
		   SELECT id, COALESCE(last_successful_tick_at, last_tick_at, created_at) AS last_successful,
		          tick_interval_seconds
		   FROM bots WHERE deleted_at IS NULL AND status = 'running'
		 ), live AS (
		   SELECT b.id FROM bots b
		   WHERE b.deleted_at IS NULL AND b.mode = 'live' AND (
		     b.status IN ('starting','running','paused')
		     OR EXISTS (SELECT 1 FROM orders o WHERE o.bot_id = b.id AND o.status IN ('pending','open','partially_filled'))
		   )
		 ), symbols AS (
		   SELECT DISTINCT symbol FROM bots
		   WHERE deleted_at IS NULL AND exchange = 'binance' AND status IN ('starting','running')
		     AND symbol IS NOT NULL AND symbol <> ''
		 )
		 SELECT
		   (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'user_id', user_id) ORDER BY id), '[]'::jsonb) FROM stopped),
		   (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'last_successful_unix', EXTRACT(EPOCH FROM (last_successful AT TIME ZONE 'UTC'))::bigint, 'interval', tick_interval_seconds) ORDER BY id), '[]'::jsonb) FROM running),
		   (SELECT COALESCE(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM bots
		     WHERE deleted_at IS NULL AND status = 'running'
		       AND (last_tick_at IS NULL OR last_tick_at <= now() - make_interval(secs => GREATEST(tick_interval_seconds, 1)))),
		   (SELECT COALESCE(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM live),
		   (SELECT COALESCE(jsonb_agg(symbol ORDER BY symbol), '[]'::jsonb) FROM symbols)`,
	).Scan(&stoppedJSON, &runningJSON, &dueJSON, &liveJSON, &symbolsJSON)
	if err != nil {
		return runtime.DispatchSnapshot{}, fmt.Errorf("load dispatch snapshot: %w", err)
	}

	decode := func(name string, encoded []byte, target any) error {
		if err := json.Unmarshal(encoded, target); err != nil {
			return fmt.Errorf("decode dispatch snapshot %s: %w", name, err)
		}

		return nil
	}

	var stopped []stoppedBot
	if err := decode("stopped bots", stoppedJSON, &stopped); err != nil {
		return runtime.DispatchSnapshot{}, err
	}
	var running []runningBot
	if err := decode("running bots", runningJSON, &running); err != nil {
		return runtime.DispatchSnapshot{}, err
	}
	var due []int64
	if err := decode("due bots", dueJSON, &due); err != nil {
		return runtime.DispatchSnapshot{}, err
	}
	var live []int64
	if err := decode("live bots", liveJSON, &live); err != nil {
		return runtime.DispatchSnapshot{}, err
	}
	var symbols []string
	if err := decode("feed symbols", symbolsJSON, &symbols); err != nil {
		return runtime.DispatchSnapshot{}, err
	}

	snapshot := runtime.DispatchSnapshot{
		StoppedBots: make([]runtime.StoppedBotWithOrders, len(stopped)),
		RunningBots: make([]runtime.RunningBot, len(running)),
		DueBotIDs:   due,
		LiveBotIDs:  live,
		FeedSymbols: symbols,
	}
	for index, bot := range stopped {
		snapshot.StoppedBots[index] = runtime.StoppedBotWithOrders{ID: bot.ID, UserID: bot.UserID}
	}
	for index, bot := range running {
		snapshot.RunningBots[index] = runtime.RunningBot{
			ID:             bot.ID,
			LastSuccessful: time.Unix(bot.LastSuccessfulUnix, 0).UTC(),
			Interval:       bot.Interval,
		}
	}

	return snapshot, nil
}

// BotActive reports whether a bot exists and is not archived.
func (s *Store) BotActive(ctx context.Context, botID int64) (bool, error) {
	var active bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM bots WHERE id = $1 AND deleted_at IS NULL)`,
		botID,
	).Scan(&active)

	return active, err
}

// SetStatus applies a command-plane status transition.
func (s *Store) SetStatus(ctx context.Context, change runtime.StatusChange) error {
	switch change.Status {
	case "running":
		_, err := s.pool.Exec(ctx,
			`UPDATE bots
			    SET status = 'running', last_tick_at = NULL, last_successful_tick_at = now(),
			        consecutive_failures = 0, last_error = NULL,
			        pause_reason = NULL, pause_reason_recorded_at = NULL, updated_at = now()
			  WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`,
			change.BotID, change.UserID,
		)
		return err
	case "paused":
		_, err := s.pool.Exec(ctx,
			`UPDATE bots
			    SET status = 'paused', pause_reason = $2, pause_reason_recorded_at = now(), updated_at = now()
			  WHERE id = $1 AND user_id = $3 AND deleted_at IS NULL`,
			change.BotID, change.PauseCause, change.UserID,
		)
		return err
	default:
		_, err := s.pool.Exec(ctx,
			`UPDATE bots
			    SET status = $2, pause_reason = NULL, pause_reason_recorded_at = NULL, updated_at = now()
			  WHERE id = $1 AND user_id = $3 AND deleted_at IS NULL`,
			change.BotID, change.Status, change.UserID,
		)
		return err
	}
}

// Pause records a safety or command pause.
func (s *Store) Pause(ctx context.Context, change runtime.PauseChange) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE bots
		    SET status = 'paused', last_error = $2, pause_reason = $3,
		        pause_reason_recorded_at = now(), updated_at = now()
		  WHERE id = $1 AND deleted_at IS NULL`,
		change.BotID, change.Message, change.Cause,
	)
	return err
}

// RecordRiskEvent inserts a risk event with the supplied pre-marshaled context.
func (s *Store) RecordRiskEvent(ctx context.Context, userID, botID int64, typ, severity, message string, metadata []byte) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO risk_events (user_id, bot_id, type, severity, message, context, created_at)
		 VALUES ($1, NULLIF($2, 0), $3, $4, $5, $6::jsonb, now())`,
		userID, botID, typ, severity, message, string(metadata),
	)
	return err
}

// RecordActivity inserts an activity row with the supplied pre-marshaled context.
func (s *Store) RecordActivity(ctx context.Context, userID, botID int64, typ, severity, message string, metadata []byte) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO activity_logs (user_id, bot_id, type, severity, message, context, created_at)
		 VALUES ($1, NULLIF($2, 0), $3, $4, $5, $6::jsonb, now())`,
		userID, botID, typ, severity, message, string(metadata),
	)
	return err
}

// KillSwitchBots returns the user's running, desired-paused bots.
func (s *Store) KillSwitchBots(ctx context.Context, userID int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id FROM bots WHERE user_id = $1 AND status <> 'stopped' AND desired_status = 'paused' AND deleted_at IS NULL ORDER BY id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RunningCount returns the number of running bots.
func (s *Store) RunningCount(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM bots WHERE status = 'running' AND deleted_at IS NULL`).Scan(&count)
	return count, err
}

// Begin implements runtime.Database.
func (s *Store) Begin(ctx context.Context) (pgx.Tx, error) {
	return s.pool.Begin(ctx)
}

// Exec implements runtime.Database.
func (s *Store) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return s.pool.Exec(ctx, sql, args...)
}

// Query implements runtime.Database.
func (s *Store) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return s.pool.Query(ctx, sql, args...)
}

// QueryRow implements runtime.Database.
func (s *Store) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return s.pool.QueryRow(ctx, sql, args...)
}
