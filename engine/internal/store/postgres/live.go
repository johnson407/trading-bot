package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/runtime"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

var _ runtime.LiveStore = (*Store)(nil)

// LatestIntentOrder returns the newest order row for one strategy intent.
func (s *Store) LatestIntentOrder(ctx context.Context, botID, gridID int64, intent strategy.OrderIntent) (*runtime.IntentOrder, error) {
	var sequence *int64
	if intent.GridLevelSequence != nil {
		value := int64(*intent.GridLevelSequence)
		sequence = &value
	}

	var order runtime.IntentOrder
	var price, quantity, filled string

	err := s.pool.QueryRow(ctx,
		`SELECT o.id, o.client_order_id, COALESCE(o.exchange_order_id, ''), o.status, o.price::text, o.quantity::text, o.filled_quantity::text
		 FROM orders o
		 LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
		 WHERE o.bot_id = $1 AND o.grid_id = $2 AND o.side = $3
		   AND (($4::bigint IS NOT NULL AND gl.sequence = $4)
		        OR ($4::bigint IS NULL AND o.grid_level_id IS NULL AND o.price = $5))
		 ORDER BY o.id DESC LIMIT 1`,
		botID, gridID, string(intent.Side), sequence, intent.Price.String(),
	).Scan(&order.ID, &order.ClientID, &order.ExchangeID, &order.Status, &price, &quantity, &filled)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}

		return nil, err
	}

	order.Price = parseDecimal(price)
	order.Quantity = parseDecimal(quantity)
	order.Filled = parseDecimal(filled)

	return &order, nil
}

// NextGeneration advances the deterministic client-order-id generation.
func (s *Store) NextGeneration(ctx context.Context, botID, gridID int64, intent strategy.OrderIntent) (int, error) {
	var sequence *int64
	if intent.GridLevelSequence != nil {
		value := int64(*intent.GridLevelSequence)
		sequence = &value
	}

	// Every row for this intent, not only terminal ones, advances the
	// generation. Open rows are handled before this point, and counting all
	// rows guarantees a completed client order ID can never be minted again.
	var count int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM orders o
		 LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
		 WHERE o.bot_id = $1 AND o.grid_id = $2 AND o.side = $3
		   AND (($4::bigint IS NOT NULL AND gl.sequence = $4)
		        OR ($4::bigint IS NULL AND o.grid_level_id IS NULL AND o.price = $5))`,
		botID, gridID, string(intent.Side), sequence, intent.Price.String(),
	).Scan(&count)
	if err != nil {
		return 0, err
	}

	return count + 1, nil
}

// PersistLiveIntent inserts a pending intent if the bot is still running.
func (s *Store) PersistLiveIntent(ctx context.Context, bot *runtime.Bot, active *runtime.GridState, levelID *int64, intent strategy.OrderIntent, clientID string) (int64, bool, error) {
	var orderID int64

	err := s.pool.QueryRow(ctx,
		`INSERT INTO orders (bot_id, grid_id, grid_level_id, client_order_id, mode, side, type, price, quantity, filled_quantity, status, requested_at, opened_at, created_at, updated_at)
		 SELECT $1, $2, $3, $4, $5, $6, 'limit', $7, $8, 0, 'pending', now(), now(), now(), now()
		 WHERE EXISTS (SELECT 1 FROM bots WHERE id = $1 AND status = 'running' AND desired_status = 'running' AND deleted_at IS NULL)
		 ON CONFLICT (bot_id, client_order_id) DO NOTHING
		 RETURNING id`,
		bot.ID, active.ID, levelID, clientID, bot.Mode, string(intent.Side), intent.Price.String(), intent.Quantity.String(),
	).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	return orderID, true, nil
}

// LivePlacementAllowed rechecks the bot status, desired status, and kill switch
// immediately before a network placement.
func (s *Store) LivePlacementAllowed(ctx context.Context, botID int64) (bool, error) {
	var status, desired string
	var killSwitch *time.Time
	if err := s.pool.QueryRow(ctx,
		`SELECT status, desired_status, kill_switch_requested_at FROM bots WHERE id = $1 AND deleted_at IS NULL`,
		botID,
	).Scan(&status, &desired, &killSwitch); err != nil {
		return false, err
	}

	return status == "running" && desired == "running" && killSwitch == nil, nil
}

// GridLevelID resolves a grid level sequence to its row id.
func (s *Store) GridLevelID(ctx context.Context, gridID int64, sequence int) (int64, bool, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `SELECT id FROM grid_levels WHERE grid_id = $1 AND sequence = $2`, gridID, sequence).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}

	return id, true, nil
}

// TouchPendingOrder refreshes a retried intent and updates its quantity.
func (s *Store) TouchPendingOrder(ctx context.Context, orderID int64, quantity decimal.Decimal) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET quantity = $2::numeric, requested_at = now(), updated_at = now() WHERE id = $1 AND status = 'pending'`,
		orderID, quantity.String(),
	)

	return err
}

// RejectLiveOrder marks an order rejected with the venue error message.
func (s *Store) RejectLiveOrder(ctx context.Context, orderID int64, message string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = 'rejected', last_error = $2, closed_at = now(), updated_at = now() WHERE id = $1`,
		orderID, message,
	)

	return err
}

// RecordLivePlacementFailure increments the bot failure counter and returns the
// new count. Archived bots are left untouched.
func (s *Store) RecordLivePlacementFailure(ctx context.Context, botID int64, message string) (int, error) {
	var failures int
	err := s.pool.QueryRow(ctx,
		`UPDATE bots SET last_error = $2, consecutive_failures = consecutive_failures + 1, updated_at = now()
		 WHERE id = $1 AND deleted_at IS NULL RETURNING consecutive_failures`,
		botID, "Live order rejected: "+message,
	).Scan(&failures)

	return failures, err
}

// LoadRiskLimits returns the admission limits for a bot.
func (s *Store) LoadRiskLimits(ctx context.Context, botID, userID int64) (int, decimal.Decimal) {
	maxOpen := defaultMaxOpenOrders
	maxNotionalRaw := defaultMaxPositionNotional
	_ = s.pool.QueryRow(ctx,
		`SELECT COALESCE(max_open_orders, $2), COALESCE(max_position_notional::text, $4) FROM risk_limits WHERE bot_id = $1
		 UNION ALL SELECT COALESCE(max_open_orders, $2), COALESCE(max_position_notional::text, $4) FROM risk_limits WHERE user_id = $3 AND scope = 'user' AND bot_id IS NULL LIMIT 1`,
		botID, defaultMaxOpenOrders, userID, defaultMaxPositionNotional,
	).Scan(&maxOpen, &maxNotionalRaw)

	return maxOpen, parseDecimal(maxNotionalRaw)
}

// ApplyLiveOrder stores an exchange order snapshot and applies any new venue
// trade fills to inventory. It reports whether a fill was newly applied.
func (s *Store) ApplyLiveOrder(ctx context.Context, bot *runtime.Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error) {
	return s.applyLiveOrder(ctx, bot, orderID, previousFilled, remote, trades, false)
}

// ApplyLiveCancel applies a confirmed operator cancel snapshot and records the
// operator-disarm marker in the same transaction as the order status.
func (s *Store) ApplyLiveCancel(ctx context.Context, bot *runtime.Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error) {
	return s.applyLiveOrder(ctx, bot, orderID, previousFilled, remote, trades, true)
}

func (s *Store) applyLiveOrder(ctx context.Context, bot *runtime.Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade, operatorCancel bool) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var activeBotID int64
	if err := tx.QueryRow(ctx,
		`SELECT id FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		bot.ID,
	).Scan(&activeBotID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}

	existingIDs := map[string]bool{}
	rows, err := tx.Query(ctx,
		`SELECT exchange_fill_id FROM fills WHERE bot_id = $1 AND order_id = $2 AND exchange = $3`,
		bot.ID, orderID, bot.Exchange,
	)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var existingID string
		if err := rows.Scan(&existingID); err != nil {
			rows.Close()
			return false, err
		}
		existingIDs[existingID] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()

	prefix := remote.ClientOrderID + "-trade-"
	unapplied := make([]exchange.Trade, 0, len(trades))
	for _, trade := range trades {
		id := runtime.LiveTradeFillID(remote.ClientOrderID, trade.TradeID)
		if existingIDs[id] {
			continue
		}
		unapplied = append(unapplied, trade)
	}
	if len(unapplied) > 0 {
		for existingID := range existingIDs {
			if !strings.HasPrefix(existingID, prefix) {
				return false, fmt.Errorf("%w: order %s", runtime.ErrLegacyFillConflict, remote.ClientOrderID)
			}
		}
	}

	buildPrevious := previousFilled
	if len(trades) > 0 && len(unapplied) == 0 {
		buildPrevious = remote.FilledQuantity
	}
	change := runtime.BuildLiveOrderChange(bot, orderID, buildPrevious, remote, unapplied)
	if change.Err != nil {
		return false, change.Err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE orders SET exchange_order_id = NULLIF($2::text, ''), status = $3::text, filled_quantity = $4::numeric,
		        last_error = NULL, closed_at = CASE WHEN $5::boolean THEN now() ELSE closed_at END, updated_at = now()
		 WHERE id = $1`,
		change.OrderID, change.ExchangeOrderID, change.Status, change.FilledQuantity.String(), change.Closed,
	); err != nil {
		return false, err
	}

	appliedFill := false
	for _, fill := range change.Fills {
		var inserted int64
		err := tx.QueryRow(ctx,
			`INSERT INTO fills (bot_id, order_id, exchange, exchange_fill_id, side, price, quantity, fee, fee_currency, filled_at, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now(), now(), now())
			 ON CONFLICT (exchange, exchange_fill_id) DO NOTHING
			 RETURNING id`,
			bot.ID, change.OrderID, fill.Exchange, fill.ExchangeID, fill.Side, fill.Price.String(), fill.Quantity.String(), fill.Fee.String(), fill.FeeCurrency,
		).Scan(&inserted)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}

		if !errors.Is(err, pgx.ErrNoRows) {
			appliedFill = true
			if _, err := tx.Exec(ctx,
				`UPDATE bots SET base_inventory = $2, quote_inventory = $3, average_entry_price = $4,
				        realized_pnl = $5, fees_paid = $6, updated_at = now() WHERE id = $1`,
				bot.ID, fill.Base.String(), fill.Quote.String(), fill.AverageEntry.String(), fill.RealizedPnL.String(), fill.Fees.String(),
			); err != nil {
				return false, err
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO inventory_ledger_entries
				 (bot_id, fill_id, side, quantity, price, base_delta, quote_delta, base_balance, quote_balance, average_entry_price, realized_pnl, created_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now())`,
				bot.ID, inserted, fill.Side, fill.Quantity.String(), fill.Price.String(),
				fill.BaseDelta.String(), fill.QuoteDelta.String(), fill.Base.String(), fill.Quote.String(), fill.AverageEntry.String(), fill.RealizedPnL.String(),
			); err != nil {
				return false, err
			}
			bot.Base, bot.Quote, bot.AverageEntry, bot.Realized, bot.Fees = fill.Base, fill.Quote, fill.AverageEntry, fill.RealizedPnL, fill.Fees
		}
	}

	if operatorCancel && change.GridState == "canceled" {
		if _, err := tx.Exec(ctx,
			`UPDATE grid_levels
			    SET state = $2::text, operator_canceled_at = now(), updated_at = now()
			  WHERE id = (SELECT grid_level_id FROM orders WHERE id = $1)`,
			change.OrderID, change.GridState,
		); err != nil {
			return false, err
		}
	} else if _, err := tx.Exec(ctx,
		`UPDATE grid_levels SET state = $2::text, updated_at = now()
		 WHERE id = (SELECT grid_level_id FROM orders WHERE id = $1)`,
		change.OrderID, change.GridState,
	); err != nil {
		return false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, err
	}

	return appliedFill, nil
}

// CloseMissingLiveOrder closes a local order the venue no longer knows.
func (s *Store) CloseMissingLiveOrder(ctx context.Context, orderID int64, gridLevelID *int64, status, state string) error {
	if _, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = $2, closed_at = now(), updated_at = now() WHERE id = $1 AND status IN ('open','partially_filled')`,
		orderID, status,
	); err != nil {
		return err
	}
	if gridLevelID != nil {
		if _, err := s.pool.Exec(ctx,
			`UPDATE grid_levels SET state = $2, updated_at = now() WHERE id = $1 AND state IN ('idle','open')`,
			*gridLevelID, state,
		); err != nil {
			return err
		}
	}

	return nil
}

// RunningLiveBotIDs returns live bots with status or open work to reconcile at
// engine start.
func (s *Store) RunningLiveBotIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `SELECT b.id FROM bots b
		WHERE b.deleted_at IS NULL AND b.mode = 'live' AND (
			b.status IN ('starting','running','paused')
			OR EXISTS (SELECT 1 FROM orders o WHERE o.bot_id = b.id AND o.status IN ('pending','open','partially_filled'))
		) ORDER BY b.id`)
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

// OpenOrders returns the bot's pending/open/partially-filled orders.
func (s *Store) OpenOrders(ctx context.Context, botID int64) ([]runtime.Order, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT o.id, o.client_order_id, COALESCE(o.exchange_order_id, ''), o.side, o.price::text, o.quantity::text,
		        o.filled_quantity::text, o.status, o.grid_id, o.grid_level_id, gl.sequence, o.opened_at
		 FROM orders o
		 LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
		 WHERE o.bot_id = $1 AND o.status IN ('pending','open','partially_filled')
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
		if err := rows.Scan(&order.ID, &order.ClientOrderID, &order.ExchangeOrderID, &order.Side, &price, &quantity,
			&filled, &order.Status, &order.GridID, &order.GridLevelID, &order.Sequence, &order.OpenedAt); err != nil {
			return nil, err
		}
		order.Price = parseDecimal(price)
		order.Quantity = parseDecimal(quantity)
		order.FilledQuantity = parseDecimal(filled)
		orders = append(orders, order)
	}

	return orders, rows.Err()
}
