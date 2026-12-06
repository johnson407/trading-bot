package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

const liveClientIDMax = 36

// Runtime keeps the live entry points so the tick, command, and scheduler paths
// do not change shape. LiveSQL and exchange calls live on LiveExecutor.
func (r *Runtime) liveClient(ctx context.Context, bot *Bot) (exchange.Client, error) {
	return r.liveExecutor.liveClient(ctx, bot)
}

// cancelClient returns a client even when the trading gate is closed: pausing
// a live bot must still be able to cancel existing orders.
func (r *Runtime) cancelClient(ctx context.Context, bot *Bot) (exchange.Client, error) {
	return r.liveExecutor.cancelClient(ctx, bot)
}

// liveClientID is deterministic for one intent generation. It is persisted
// before the network call and reused when a pending order is retried.
func liveClientID(botID, gridID int64, sequence *int, strategyKey, side string, generation int) string {
	key := "s" + sanitizeClientKey(strategyKey)
	if sequence != nil {
		key = fmt.Sprintf("l%d", *sequence)
	}

	id := fmt.Sprintf("go-b%d-g%d-%s-%s-%d", botID, gridID, key, side, generation)
	if len(id) <= liveClientIDMax {
		return id
	}

	sum := sha256.Sum256([]byte(id))

	return "go-" + hex.EncodeToString(sum[:14])
}

func sanitizeClientKey(value string) string {
	value = strings.ToLower(value)
	var builder strings.Builder

	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			builder.WriteRune(character)
		}
	}

	if builder.Len() == 0 {
		return "x"
	}

	return builder.String()
}

type intentOrder struct {
	ID         int64
	ClientID   string
	ExchangeID string
	Status     string
	Price      decimal.Decimal
	Quantity   decimal.Decimal
	Filled     decimal.Decimal
}

// IntentOrder is the store view of the newest order for one intent.
type IntentOrder = intentOrder

func (r *Runtime) placeLiveOrders(ctx context.Context, bot *Bot, active *gridState, intents []strategy.OrderIntent, snapshotOpen []openOrder, snapshotLimits *RiskLimits) (int, error) {
	// placeOrders already filters before dispatch; keep the filter here as well
	// so direct callers cannot bypass the crossed-intent rule. It is idempotent.
	intents = r.filterCrossedIntents(ctx, bot, intents)
	return r.liveExecutor.place(ctx, r, bot, active, intents, snapshotOpen, snapshotLimits)
}

func orderRiskState(open []openOrder) (map[string]bool, map[int]bool, decimal.Decimal, decimal.Decimal) {
	atPrice := map[string]bool{}
	atSequence := map[int]bool{}
	openBuyNotional := decimal.Zero()
	reservedSell := decimal.Zero()

	for _, order := range open {
		// A pending row has not necessarily reached the exchange yet; it must
		// not block its own lookup-before-retry path.
		if order.Status == "pending" {
			continue
		}
		atPrice[order.Price.String()] = true
		if order.Sequence != nil {
			atSequence[*order.Sequence] = true
		}
		remaining := order.Quantity.Sub(order.FilledQuantity)
		if order.Side == "buy" {
			openBuyNotional = openBuyNotional.Add(order.Price.Mul(remaining))
		} else {
			reservedSell = reservedSell.Add(remaining)
		}
	}

	return atPrice, atSequence, openBuyNotional, reservedSell
}

// roundOrderValue truncates toward zero to the venue's tick/step size. When a
// venue only reports decimal precision, that precision is used as the step.
func roundOrderValue(value decimal.Decimal, step decimal.Decimal, precision int) (decimal.Decimal, bool) {
	if step.IsPositive() {
		rounded, err := value.TruncateToStep(step)

		return rounded, err == nil
	}

	if precision < 0 || precision > decimal.Scale {
		return decimal.Decimal{}, false
	}

	rounded, err := value.Round(precision, decimal.RoundDown)

	return rounded, err == nil
}

func isNotFound(err error) bool {
	var exchangeError *exchange.Error

	return errors.As(err, &exchangeError) && exchangeError.Type == exchange.ErrorNotFound
}

// applyLiveOrder stores an exchange order snapshot and applies any new fill to
// inventory. previousFilled is the local filled quantity before this snapshot.
func (r *Runtime) applyLiveOrder(ctx context.Context, stats *tickStats, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) error {
	return r.liveExecutor.apply(ctx, stats, r, bot, orderID, previousFilled, remote)
}

// syncLiveOrders reconciles the bot's open/pending live orders with the
// exchange. It serializes with ticks and control commands for the same bot.
func (r *Runtime) syncLiveOrders(ctx context.Context, bot *Bot, force bool) error {
	return r.liveExecutor.sync(ctx, r, bot, force)
}

// syncLiveOrdersLocked is the reconciliation body. The caller must hold the
// bot lock (a tick already does). It deliberately does not depend on the live
// gate: a closed gate must still apply fills and cancel resting orders.
func (r *Runtime) syncLiveOrdersLocked(ctx context.Context, bot *Bot, force bool) error {
	return r.liveExecutor.syncLocked(ctx, r, bot, force)
}

func (r *Runtime) orderSyncDue(botID int64) bool {
	return r.liveExecutor.orderSyncDue(botID)
}

func (r *Runtime) orderSyncBlocked(botID int64) bool {
	return r.liveExecutor.orderSyncBlocked(botID)
}

// recordOrderSyncError honors Retry-After instead of retrying a rate-limited
// venue at the fixed sync cadence.
func (r *Runtime) recordOrderSyncError(botID int64, err error) {
	r.liveExecutor.recordOrderSyncError(botID, err)
}

func (r *Runtime) markOrderSync(botID int64) {
	r.liveExecutor.markOrderSync(botID)
}

// syncAllLiveOrders runs at engine start so fills and cancellations that
// happened while the engine was down are applied before the first tick.
func (r *Runtime) syncAllLiveOrders(ctx context.Context, force bool) {
	if r.liveStore == nil {
		return
	}

	// Paused bots can still have resting orders, and a stopped bot may have
	// been interrupted mid-cancel. Reconcile anything live with open work.
	ids, err := r.liveStore.RunningLiveBotIDs(ctx)
	if err != nil {
		r.logger.Error("load live bots for startup reconcile failed", "error_type", fmt.Sprintf("%T", err))

		return
	}

	r.syncLiveOrdersByID(ctx, force, ids)
}

// syncLiveOrdersByID reconciles a preloaded set of live bots. The scheduler
// passes the dispatch snapshot's ids so live sync and due dispatch observe the
// same pass without an extra query.
func (r *Runtime) syncLiveOrdersByID(ctx context.Context, force bool, ids []int64) {
	if r.liveStore == nil {
		return
	}

	for _, id := range ids {
		bot, err := r.loadBot(ctx, id)
		if err != nil {
			continue
		}
		if err := r.syncLiveOrders(ctx, bot, force); err != nil {
			r.logger.Error("live order reconcile failed", "bot_id", id, "error_type", fmt.Sprintf("%T", err))
		}
	}
}

// liveBalanceAllowsStart applies the free-quote balance check before a live bot
// starts. It never falls back to paper.
func (r *Runtime) liveBalanceAllowsStart(ctx context.Context, bot *Bot) error {
	return r.liveExecutor.balanceAllowsStart(ctx, bot)
}

func liveFillFee(price, quantity, filledQuantity, configuredRate decimal.Decimal, reported *decimal.Decimal) decimal.Decimal {
	if !quantity.IsPositive() || !filledQuantity.IsPositive() {
		return decimal.Zero()
	}

	if reported != nil {
		fee, err := reported.Mul(quantity).Div(filledQuantity)
		if err != nil {
			return decimal.Zero()
		}

		return fee
	}

	return price.Mul(quantity).Mul(configuredRate)
}

func (r *Runtime) cancelLiveOrder(ctx context.Context, bot *Bot, order openOrder, operator bool) (bool, error) {
	return r.liveExecutor.cancel(ctx, r, bot, order, operator)
}
