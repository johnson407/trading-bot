package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
	symbolpkg "github.com/johnson407/trading-bot/engine/internal/symbol"
)

var (
	errLiveStoreMissing = errors.New("live store is not configured")
	errLiveFillDeferred = errors.New("live fill reconciliation deferred")
)

// LiveExecutor owns live placement, cancellation, order sync, and venue-fill
// application. All persistence goes through its LiveStore; it holds no
// database pool.
type LiveExecutor struct {
	store             LiveStore
	clients           LiveClientFactory
	liveTrading       bool
	orderSyncInterval time.Duration
	now               func() time.Time
	logger            *slog.Logger

	syncMu             sync.Mutex
	lastOrderSync      map[int64]time.Time
	orderSyncNotBefore map[int64]time.Time
}

func newLiveExecutor(store LiveStore, clients LiveClientFactory, liveTrading bool, interval time.Duration, now func() time.Time, logger *slog.Logger) *LiveExecutor {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}

	return &LiveExecutor{
		store:              store,
		clients:            clients,
		liveTrading:        liveTrading,
		orderSyncInterval:  interval,
		now:                now,
		logger:             logger,
		lastOrderSync:      map[int64]time.Time{},
		orderSyncNotBefore: map[int64]time.Time{},
	}
}

func (e *LiveExecutor) liveClient(ctx context.Context, bot *Bot) (exchange.Client, error) {
	if !e.liveTrading {
		return nil, exchange.ErrLiveDisabled
	}
	if e.clients == nil {
		return nil, fmt.Errorf("no live exchange client is configured")
	}

	return e.clients(ctx, bot)
}

// cancelClient returns a client even when the trading gate is closed: pausing
// a live bot must still be able to cancel existing orders.
func (e *LiveExecutor) cancelClient(ctx context.Context, bot *Bot) (exchange.Client, error) {
	if e.clients == nil {
		return nil, fmt.Errorf("no live exchange client is configured")
	}

	return e.clients(ctx, bot)
}

func (e *LiveExecutor) place(ctx context.Context, r *Runtime, bot *Bot, active *gridState, intents []strategy.OrderIntent, snapshotOpen []openOrder, snapshotLimits *RiskLimits) (int, error) {
	if active == nil || len(intents) == 0 {
		return 0, nil
	}
	if e.store == nil {
		return 0, errLiveStoreMissing
	}

	intents = strategy.SortOrderIntents(intents, placementPrice(bot))

	if !e.liveTrading {
		return 0, exchange.ErrLiveDisabled
	}
	if e.orderSyncBlocked(bot.ID) {
		return 0, nil
	}

	client, err := e.liveClient(ctx, bot)
	if err != nil {
		return 0, err
	}

	rules, err := client.Rules(ctx, bot.Symbol)
	if err != nil {
		return 0, err
	}

	open := snapshotOpen
	if open == nil {
		open, err = e.store.OpenOrders(ctx, bot.ID)
		if err != nil {
			return 0, err
		}
	}
	openCount := 0
	for _, order := range open {
		if order.Status != "pending" {
			openCount++
		}
	}

	maxOpen := defaultMaxOpen
	maxNotional := mustDecimal(defaultMaxNotional)
	if snapshotLimits != nil {
		maxOpen = snapshotLimits.MaxOpenOrders
		maxNotional = snapshotLimits.MaxPositionNotional
	} else {
		maxOpen, maxNotional = e.store.LoadRiskLimits(ctx, bot.ID, bot.UserID)
	}
	baseCurrency, err := symbolpkg.Base(bot.Symbol)
	if err != nil {
		return 0, err
	}
	atPrice, atSequence, openBuyNotional, reservedSell := orderRiskState(open)
	operatorCanceled := operatorDisarmedSequences(active)
	openBuyFee := openBuyNotional.Mul(bot.FeeRate)

	placed := 0
	positionLimitSkips := 0
	projectedNotional := ""
	skips := &orderSkips{}
	deferrals := &sellDeferrals{}
	var baseBalance decimal.Decimal
	baseBalanceLoaded := false
	baseBalanceFailed := false
	sellsPlaced := decimal.Zero()
	defer func() {
		r.recordPositionLimitSkips(ctx, bot, positionLimitSkips, projectedNotional)
		r.recordInvalidOrderSkips(ctx, bot, skips)
		r.recordSellDeferrals(ctx, bot, deferrals)
	}()
placementLoop:
	for _, intent := range intents {
		if !intent.Price.IsPositive() || !intent.Quantity.IsPositive() {
			skips.add("non_positive")
			continue
		}

		// A grid calculates at scale 16, but venues only accept prices and
		// quantities that are exact multiples of their tick/step size. Rounding
		// happens before the client order ID is derived so a retry targets the
		// same intent and the same rounded order.
		price, ok := roundOrderValue(intent.Price, rules.PriceStep, rules.PricePrecision)
		if !ok {
			skips.add("price_precision")
			continue
		}
		quantity, ok := roundOrderValue(intent.Quantity, rules.AmountStep, rules.AmountPrecision)
		if !ok {
			skips.add("quantity_precision")
			continue
		}
		if !price.IsPositive() || !quantity.IsPositive() {
			skips.add("rounded_to_zero")
			continue
		}

		intent.Price = price
		intent.Quantity = quantity

		if atPrice[intent.Price.String()] {
			continue
		}
		if intent.GridLevelSequence != nil && (atSequence[*intent.GridLevelSequence] || operatorCanceled[*intent.GridLevelSequence]) {
			continue
		}

		cappedByInventory := false
		if intent.Side == strategy.SideSell {
			localAvailable := bot.Base.Sub(reservedSell)
			if localAvailable.IsNegative() {
				localAvailable = decimal.Zero()
			}

			if !baseBalanceLoaded && !baseBalanceFailed {
				balances, balanceErr := client.Balances(ctx)
				if balanceErr != nil {
					baseBalanceFailed = true
					e.recordOrderSyncError(bot.ID, balanceErr)
					e.logger.Warn("live sell balance lookup failed; deferring sells", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", balanceErr))
				} else {
					baseBalance = decimal.Zero()
					for _, balance := range balances {
						if strings.EqualFold(balance.Asset, baseCurrency) {
							baseBalance = balance.Free
							break
						}
					}
					baseBalanceLoaded = true
				}
			}
			if baseBalanceFailed || !baseBalanceLoaded {
				continue
			}

			exchangeAvailable := baseBalance.Sub(sellsPlaced)
			if exchangeAvailable.IsNegative() {
				exchangeAvailable = decimal.Zero()
			}
			available := localAvailable
			if exchangeAvailable.LessThan(available) {
				available = exchangeAvailable
			}
			capped, capOK := roundOrderValue(available, rules.AmountStep, rules.AmountPrecision)
			if !capOK {
				skips.add("quantity_precision")
				continue
			}
			if capped.LessThan(intent.Quantity) {
				intent.Quantity = capped
				cappedByInventory = true
			}
			if !intent.Quantity.IsPositive() {
				if err := e.touchPendingSellQuantity(ctx, bot, active, intent, intent.Quantity); err != nil {
					return placed, err
				}
				continue
			}
		}

		if rules.MinAmount.IsPositive() && intent.Quantity.LessThan(rules.MinAmount) {
			if intent.Side == strategy.SideSell {
				if err := e.touchPendingSellQuantity(ctx, bot, active, intent, intent.Quantity); err != nil {
					return placed, err
				}
				if cappedByInventory {
					deferrals.add("below_min_amount")
					continue
				}
			}
			skips.add("below_min_amount")
			continue
		}
		if rules.MinNotional.IsPositive() && intent.Price.Mul(intent.Quantity).LessThan(rules.MinNotional) {
			if intent.Side == strategy.SideSell {
				if err := e.touchPendingSellQuantity(ctx, bot, active, intent, intent.Quantity); err != nil {
					return placed, err
				}
				if cappedByInventory {
					deferrals.add("below_min_notional")
					continue
				}
			}
			skips.add("below_min_notional")
			continue
		}
		if intent.Side == strategy.SideSell && intent.Quantity.Add(reservedSell).GreaterThan(bot.Base) {
			continue
		}

		verdict := execution.Admit(
			execution.Candidate{Side: execution.Side(intent.Side), Price: intent.Price, Quantity: intent.Quantity},
			execution.AdmissionState{
				FreeQuote:       bot.Quote,
				BaseInventory:   bot.Base,
				OpenBuyNotional: openBuyNotional,
				OpenBuyFee:      openBuyFee,
				OpenOrderCount:  openCount + placed,
			},
			execution.AdmissionLimits{
				FeeRate:             bot.FeeRate,
				MaxPositionNotional: maxNotional,
				MaxOpenOrders:       maxOpen,
			},
		)
		if !verdict.Allowed {
			switch verdict.Reason {
			case execution.ReasonOpenOrderLimit:
				break placementLoop
			case execution.ReasonPositionLimit:
				positionLimitSkips++
				projectedNotional = verdict.ProjectedNotional.String()
			case execution.ReasonInvalidOrder:
				skips.add("non_positive")
			}
			continue
		}

		// Recheck the gate and kill switch immediately before every network
		// placement; a stop may have arrived since the tick started.
		allowed, err := e.store.LivePlacementAllowed(ctx, bot.ID)
		if err != nil {
			return placed, err
		}
		if !allowed {
			break
		}

		existing, err := e.store.LatestIntentOrder(ctx, bot.ID, active.ID, intent)
		if err != nil {
			return placed, err
		}
		if existing == nil {
			// Fall back to a matching pending row from the open snapshot. This
			// keeps a persist-before-place retry on the same client order ID even
			// if the grid-level join changed shape.
			for index := range open {
				row := open[index]
				if row.Status == "pending" && row.Side == string(intent.Side) && row.Price.Equals(intent.Price) {
					existing = &intentOrder{
						ID: row.ID, ClientID: row.ClientOrderID, ExchangeID: row.ExchangeOrderID,
						Status: row.Status, Price: row.Price, Quantity: row.Quantity, Filled: row.FilledQuantity,
					}
					break
				}
			}
		}

		clientID := ""
		orderID := int64(0)
		if existing != nil {
			switch existing.Status {
			case "open", "partially_filled":
				continue
			case "pending":
				remote, lookupErr := client.OrderByClientID(ctx, bot.Symbol, existing.ClientID)
				if lookupErr == nil {
					if err := e.apply(ctx, nil, r, bot, existing.ID, existing.Filled, remote); err != nil {
						if errors.Is(err, errLiveFillDeferred) {
							continue
						}
						return placed, err
					}
					continue
				}
				if !isNotFound(lookupErr) {
					// Unknown outcome: leave the pending row for reconciliation
					// instead of placing a second order.
					e.logger.Warn("live order lookup failed; leaving the intent pending", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", lookupErr))
					continue
				}
				clientID = existing.ClientID
				orderID = existing.ID
			default:
				// Terminal order: a new intent needs a fresh generation.
			}
		}

		if clientID == "" {
			generation, err := e.store.NextGeneration(ctx, bot.ID, active.ID, intent)
			if err != nil {
				return placed, err
			}
			clientID = liveClientID(bot.ID, active.ID, intent.GridLevelSequence, bot.StrategyKey, string(intent.Side), generation)
		}

		var levelID *int64
		if intent.GridLevelSequence != nil {
			id, ok, err := e.store.GridLevelID(ctx, active.ID, *intent.GridLevelSequence)
			if err != nil {
				return placed, err
			}
			if !ok {
				r.riskEvent(ctx, bot.UserID, bot.ID, "order.level_missing", "warning", "Grid level was missing during order placement.", map[string]any{"sequence": *intent.GridLevelSequence})
				continue
			}
			levelID = &id
		}

		if orderID == 0 {
			var inserted bool
			orderID, inserted, err = e.store.PersistLiveIntent(ctx, bot, active, levelID, intent, clientID)
			if err != nil {
				return placed, err
			}
			if !inserted {
				continue
			}
		} else if err := e.store.TouchPendingOrder(ctx, orderID, intent.Quantity); err != nil {
			return placed, err
		}

		order, err := client.PlaceLimit(ctx, exchange.PlaceRequest{
			Symbol:        bot.Symbol,
			Side:          exchange.Side(intent.Side),
			Price:         intent.Price,
			Quantity:      intent.Quantity,
			ClientOrderID: clientID,
		})
		if err != nil {
			var exchangeError *exchange.Error

			// A duplicate client-order-id acknowledgement means the previous
			// attempt may already be live. Adopt it instead of marking the
			// intent rejected and losing track of a real order.
			if errors.As(err, &exchangeError) && exchangeError.Type == exchange.ErrorRejected && strings.Contains(strings.ToLower(exchangeError.Message), "duplicate") {
				remote, lookupErr := client.OrderByClientID(ctx, bot.Symbol, clientID)
				if lookupErr == nil {
					if applyErr := e.apply(ctx, nil, r, bot, orderID, decimal.Zero(), remote); applyErr != nil {
						if errors.Is(applyErr, errLiveFillDeferred) {
							continue
						}
						return placed, applyErr
					}
					continue
				}
				if !isNotFound(lookupErr) {
					r.activity(ctx, bot.UserID, bot.ID, "order.placement_unknown", "warning", "A duplicate live order acknowledgement could not be resolved; reconciliation will look it up.", map[string]any{"client_order_id": clientID})
					continue
				}
			}

			if errors.As(err, &exchangeError) && (exchangeError.Type == exchange.ErrorRejected || exchangeError.Type == exchange.ErrorInsufficientFunds || exchangeError.Type == exchange.ErrorAuthentication) {
				_ = e.store.RejectLiveOrder(ctx, orderID, exchangeError.Message)
				r.riskEvent(ctx, bot.UserID, bot.ID, "risk.live_order_rejected", "critical", "A live order was rejected; no open order was recorded.", map[string]any{"client_order_id": clientID, "error_type": string(exchangeError.Type)})
				e.placementFailure(ctx, r, bot, exchangeError.Message, exchangeError.Type == exchange.ErrorAuthentication || exchangeError.Type == exchange.ErrorInsufficientFunds)
				continue
			}

			// Connection, rate-limit, or unknown outcome: keep the row pending so
			// reconciliation can look it up by client order ID before any retry.
			e.recordOrderSyncError(bot.ID, err)
			r.activity(ctx, bot.UserID, bot.ID, "order.placement_unknown", "warning", "A live order has an unknown outcome; reconciliation will look it up before retrying.", map[string]any{"client_order_id": clientID})
			continue
		}

		if err := e.apply(ctx, nil, r, bot, orderID, decimal.Zero(), order); err != nil && !errors.Is(err, errLiveFillDeferred) {
			return placed, err
		}

		atPrice[intent.Price.String()] = true
		if intent.GridLevelSequence != nil {
			atSequence[*intent.GridLevelSequence] = true
		}
		if intent.Side == strategy.SideBuy {
			openBuyNotional = openBuyNotional.Add(intent.Price.Mul(intent.Quantity))
			openBuyFee = openBuyNotional.Mul(bot.FeeRate)
		} else {
			reservedSell = reservedSell.Add(intent.Quantity)
			sellsPlaced = sellsPlaced.Add(intent.Quantity)
		}
		placed++
	}

	return placed, nil
}

// touchPendingSellQuantity keeps a persisted pending sell aligned with the
// capped quantity when the capped order is skipped below venue minimums. It
// leaves non-pending rows and missing intents untouched.
func (e *LiveExecutor) touchPendingSellQuantity(ctx context.Context, bot *Bot, active *gridState, intent strategy.OrderIntent, quantity decimal.Decimal) error {
	if active == nil || intent.Side != strategy.SideSell {
		return nil
	}

	existing, err := e.store.LatestIntentOrder(ctx, bot.ID, active.ID, intent)
	if err != nil {
		return err
	}
	if existing == nil || existing.Status != "pending" {
		return nil
	}

	return e.store.TouchPendingOrder(ctx, existing.ID, quantity)
}

// placementFailure counts rejected placements instead of repeating a critical
// risk event on every tick. Authentication and insufficient-funds failures
// pause immediately because every retry would fail the same way.
func (e *LiveExecutor) placementFailure(ctx context.Context, r *Runtime, bot *Bot, message string, immediate bool) {
	if e.store == nil {
		return
	}
	runes := []rune(message)
	if len(runes) > 500 {
		message = string(runes[:497]) + "..."
	}

	failures, err := e.store.RecordLivePlacementFailure(ctx, bot.ID, message)
	if err != nil {
		return
	}

	if immediate || failures >= 3 {
		if err := r.pause(ctx, nil, bot, pauseCauseTickFailure, "Bot paused after live order placement failures: "+message, "exchange.failure_threshold", "exchange.failure_threshold", "critical"); err != nil {
			e.logger.Error("pause after live placement failures failed", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", err))
		}
	}
}

// apply stores an exchange order snapshot and applies any new fill to
// inventory. previousFilled is the local filled quantity before this snapshot.
func (e *LiveExecutor) apply(ctx context.Context, stats *tickStats, r *Runtime, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) error {
	return e.applyWith(ctx, stats, r, bot, orderID, previousFilled, remote, false)
}

func (e *LiveExecutor) applyOperatorCancel(ctx context.Context, stats *tickStats, r *Runtime, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) error {
	return e.applyWith(ctx, stats, r, bot, orderID, previousFilled, remote, true)
}

func (e *LiveExecutor) applyWith(ctx context.Context, stats *tickStats, r *Runtime, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, operatorCancel bool) error {
	if e.store == nil {
		return errLiveStoreMissing
	}

	var trades []exchange.Trade
	if remote.FilledQuantity.GreaterThan(previousFilled) {
		client, clientErr := e.cancelClient(ctx, bot)
		if clientErr != nil {
			e.recordOrderSyncError(bot.ID, clientErr)
			e.logger.Warn("live trade lookup client unavailable; leaving fill pending", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", clientErr))

			return fmt.Errorf("%w: trade lookup client unavailable", errLiveFillDeferred)
		}

		fetched, tradeErr := client.OrderTrades(ctx, bot.Symbol, remote.ExchangeOrderID)
		if tradeErr != nil {
			e.recordOrderSyncError(bot.ID, tradeErr)
			e.logger.Warn("live order trade lookup failed; leaving fill pending", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", tradeErr))

			return fmt.Errorf("%w: trade lookup failed", errLiveFillDeferred)
		}

		sum := decimal.Zero()
		seenTradeIDs := make(map[string]struct{}, len(fetched))
		for _, trade := range fetched {
			tradeID := strings.TrimSpace(trade.TradeID)
			if tradeID == "" {
				e.logger.Warn("live order venue trade is missing an ID; leaving fill pending",
					"bot_id", bot.ID, "client_order_id", remote.ClientOrderID)

				return fmt.Errorf("%w: venue trade is missing an ID", errLiveFillDeferred)
			}
			if _, duplicate := seenTradeIDs[tradeID]; duplicate {
				e.logger.Warn("live order venue trades contain a duplicate ID; leaving fill pending",
					"bot_id", bot.ID, "client_order_id", remote.ClientOrderID)

				return fmt.Errorf("%w: duplicate venue trade ID", errLiveFillDeferred)
			}
			seenTradeIDs[tradeID] = struct{}{}
			sum = sum.Add(trade.Quantity)
		}
		if len(fetched) == 0 || !sum.Equals(remote.FilledQuantity) {
			e.logger.Warn("live order venue trades are incomplete; leaving fill pending",
				"bot_id", bot.ID, "client_order_id", remote.ClientOrderID)

			return fmt.Errorf("%w: venue trades are incomplete", errLiveFillDeferred)
		}
		trades = fetched
	}

	var applied bool
	var err error
	if operatorCancel {
		applied, err = e.store.ApplyLiveCancel(ctx, bot, orderID, previousFilled, remote, trades)
	} else {
		applied, err = e.store.ApplyLiveOrder(ctx, bot, orderID, previousFilled, remote, trades)
	}
	if errors.Is(err, ErrLegacyFillConflict) {
		if bot.Status != "paused" {
			if pauseErr := r.pause(ctx, stats, bot, pauseCauseReconciliation,
				"Live order has legacy synthetic fills that conflict with venue trade fills.",
				"bot.reconciliation_conflict", "", "critical"); pauseErr != nil {
				return pauseErr
			}
		}

		return nil
	}
	if err != nil {
		return err
	}
	if !applied {
		return nil
	}

	if stats != nil {
		stats.liveFills++
	}
	r.activity(ctx, bot.UserID, bot.ID, "order.filled", "info", "Live order filled.", map[string]any{
		"client_order_id": remote.ClientOrderID, "exchange": bot.Exchange,
	})

	return nil
}

// sync reconciles the bot's open/pending live orders with the exchange. It
// serializes with ticks and control commands for the same bot.
func (e *LiveExecutor) sync(ctx context.Context, r *Runtime, bot *Bot, force bool) error {
	return r.withBotLock(ctx, bot.ID, func(ctx context.Context) error {
		return e.syncLocked(ctx, r, bot, force)
	})
}

// syncLocked is the reconciliation body. The caller must hold the bot lock (a
// tick already does). It deliberately does not depend on the live gate: a
// closed gate must still apply fills and cancel resting orders.
func (e *LiveExecutor) syncLocked(ctx context.Context, r *Runtime, bot *Bot, force bool) error {
	if !bot.live() {
		return nil
	}
	if e.store == nil {
		return errLiveStoreMissing
	}

	if e.orderSyncBlocked(bot.ID) {
		return nil
	}
	if !force && !e.orderSyncDue(bot.ID) {
		return nil
	}

	orders, err := e.store.OpenOrders(ctx, bot.ID)
	if err != nil {
		return err
	}
	if len(orders) == 0 {
		e.markOrderSync(bot.ID)

		return nil
	}

	client, err := e.cancelClient(ctx, bot)
	if err != nil {
		return err
	}

	remoteOpen, err := client.OpenOrders(ctx, bot.Symbol)
	if err != nil {
		e.recordOrderSyncError(bot.ID, err)

		return nil
	}

	openByClient := make(map[string]exchange.Order, len(remoteOpen))
	for _, order := range remoteOpen {
		openByClient[order.ClientOrderID] = order
	}

	for _, local := range orders {
		if e.orderSyncBlocked(bot.ID) {
			break
		}

		remote, exists := openByClient[local.ClientOrderID]
		if !exists {
			lookup, lookupErr := client.OrderByClientID(ctx, bot.Symbol, local.ClientOrderID)
			if lookupErr != nil {
				if isNotFound(lookupErr) {
					if err := e.closeMissing(ctx, r, bot, local); err != nil {
						return err
					}

					continue
				}

				e.recordOrderSyncError(bot.ID, lookupErr)
				e.logger.Warn("live order lookup failed during sync", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", lookupErr))

				break
			}
			remote = lookup
		}

		if err := e.apply(ctx, nil, r, bot, local.ID, local.FilledQuantity, remote); err != nil {
			if errors.Is(err, errLiveFillDeferred) {
				continue
			}
			return err
		}
	}

	if !e.orderSyncBlocked(bot.ID) {
		e.markOrderSync(bot.ID)
	}

	return nil
}

// closeMissing treats an order the venue no longer knows as terminal. The local
// row would otherwise stay open forever and block its grid level.
func (e *LiveExecutor) closeMissing(ctx context.Context, r *Runtime, bot *Bot, local openOrder) error {
	if local.Status == "pending" {
		// A pending intent was never confirmed: leave it for the
		// lookup-before-retry path instead of guessing that it is gone.
		return nil
	}
	if e.store == nil {
		return errLiveStoreMissing
	}

	status := "canceled"
	state := "canceled"
	if local.Quantity.IsPositive() && local.FilledQuantity.GreaterThanOrEqual(local.Quantity) {
		status = "filled"
		state = "filled"
	}

	if err := e.store.CloseMissingLiveOrder(ctx, local.ID, local.GridLevelID, status, state); err != nil {
		return err
	}

	r.activity(ctx, bot.UserID, bot.ID, "order.missing_at_exchange", "warning", "An open order was no longer known by the exchange; it was closed locally.", map[string]any{
		"client_order_id": local.ClientOrderID,
	})

	return nil
}

func (e *LiveExecutor) orderSyncDue(botID int64) bool {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	last, ok := e.lastOrderSync[botID]
	if !ok {
		return true
	}

	return e.now().Sub(last) >= e.orderSyncInterval
}

func (e *LiveExecutor) orderSyncBlocked(botID int64) bool {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	until, ok := e.orderSyncNotBefore[botID]

	return ok && e.now().Before(until)
}

// recordOrderSyncError honors Retry-After instead of retrying a rate-limited
// venue at the fixed sync cadence.
func (e *LiveExecutor) recordOrderSyncError(botID int64, err error) {
	var exchangeError *exchange.Error
	if !errors.As(err, &exchangeError) || exchangeError.RetryAfter <= 0 {
		return
	}

	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	e.orderSyncNotBefore[botID] = e.now().Add(exchangeError.RetryAfter)
}

func (e *LiveExecutor) markOrderSync(botID int64) {
	e.syncMu.Lock()
	defer e.syncMu.Unlock()

	e.lastOrderSync[botID] = e.now()
	delete(e.orderSyncNotBefore, botID)
}

// balanceAllowsStart applies the free-quote balance check before a live bot
// starts. It never falls back to paper.
func (e *LiveExecutor) balanceAllowsStart(ctx context.Context, bot *Bot) error {
	client, err := e.liveClient(ctx, bot)
	if err != nil {
		return err
	}

	balances, err := client.Balances(ctx)
	if err != nil {
		return err
	}

	quote, err := symbolpkg.Quote(bot.Symbol)
	if err != nil {
		return err
	}

	available := decimal.Zero()
	for _, balance := range balances {
		if balance.Asset == quote {
			available = balance.Free
			break
		}
	}

	if available.LessThan(bot.Capital) {
		return fmt.Errorf("insufficient %s balance for live bot %d: required %s, available %s", quote, bot.ID, bot.Capital.String(), available.String())
	}

	return nil
}

func (e *LiveExecutor) cancel(ctx context.Context, r *Runtime, bot *Bot, order openOrder, operator bool) (bool, error) {
	client, err := e.cancelClient(ctx, bot)
	if err != nil {
		return false, err
	}

	apply := func(remote exchange.Order) error {
		if operator {
			return e.applyOperatorCancel(ctx, nil, r, bot, order.ID, order.FilledQuantity, remote)
		}

		return e.apply(ctx, nil, r, bot, order.ID, order.FilledQuantity, remote)
	}

	remote, err := client.Cancel(ctx, bot.Symbol, order.ExchangeOrderID, order.ClientOrderID)
	if err == nil {
		// The cancel response is the final exchange snapshot. Apply it before
		// the caller marks the remainder canceled, so a fill that raced the
		// cancel is never discarded.
		if err := apply(remote); err != nil {
			return false, err
		}

		return remote.Status == exchange.StatusCanceled || remote.Status == exchange.StatusRejected, nil
	}
	if !isNotFound(err) {
		return false, err
	}

	// The venue may have already filled or canceled the order, or the cancel
	// landed while the response was lost. Look it up before declaring victory.
	if order.ClientOrderID == "" {
		return false, nil
	}

	remote, lookupErr := client.OrderByClientID(ctx, bot.Symbol, order.ClientOrderID)
	if lookupErr == nil {
		if err := apply(remote); err != nil {
			return false, err
		}

		return remote.Status == exchange.StatusCanceled || remote.Status == exchange.StatusRejected, nil
	}
	if isNotFound(lookupErr) {
		return true, nil
	}

	return false, lookupErr
}
