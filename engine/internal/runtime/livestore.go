package runtime

import (
	"context"
	"strings"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
	symbolpkg "github.com/johnson407/trading-bot/engine/internal/symbol"
)

// LiveOrderChange is an exchange order snapshot plus the optional fill,
// inventory, and ledger values that accompany a newly filled quantity.
type LiveOrderChange struct {
	OrderID         int64
	ExchangeOrderID string
	Status          string
	FilledQuantity  decimal.Decimal
	Closed          bool
	GridState       string
	Fill            *LiveFill
	Err             error
}

// LiveFill is one newly applied venue fill and the balances it produced.
type LiveFill struct {
	ClientOrderID string
	Exchange      string
	ExchangeID    string
	Side          string
	Price         decimal.Decimal
	Quantity      decimal.Decimal
	Fee           decimal.Decimal
	FeeCurrency   string

	Base         decimal.Decimal
	Quote        decimal.Decimal
	AverageEntry decimal.Decimal
	RealizedPnL  decimal.Decimal
	Fees         decimal.Decimal
	BaseDelta    decimal.Decimal
	QuoteDelta   decimal.Decimal
}

// liveStoreFactoryForPool is installed by the test export so pool-only
// construction can still exercise live paths without an import cycle between
// this package and the postgres store. Production always injects WithLiveStore.
var liveStoreFactoryForPool func(Database) LiveStore

// LiveStore owns the SQL used by live placement, cancellation, order sync, and
// live reconciliation. The runtime keeps the exchange calls; every row read or
// written around them goes through this interface.
type LiveStore interface {
	// LatestIntentOrder returns the newest order row for one strategy intent.
	LatestIntentOrder(ctx context.Context, botID, gridID int64, intent strategy.OrderIntent) (*IntentOrder, error)
	// NextGeneration advances the deterministic client-order-id generation.
	NextGeneration(ctx context.Context, botID, gridID int64, intent strategy.OrderIntent) (int, error)
	// PersistLiveIntent inserts a pending intent if the bot is still running.
	PersistLiveIntent(ctx context.Context, bot *Bot, active *GridState, levelID *int64, intent strategy.OrderIntent, clientID string) (int64, bool, error)
	// LivePlacementAllowed rechecks the bot status, desired status, and kill
	// switch immediately before a network placement.
	LivePlacementAllowed(ctx context.Context, botID int64) (bool, error)
	// GridLevelID resolves a grid level sequence to its row id.
	GridLevelID(ctx context.Context, gridID int64, sequence int) (int64, bool, error)
	// TouchPendingOrder refreshes the requested timestamp of a retried intent.
	TouchPendingOrder(ctx context.Context, orderID int64) error
	// RejectLiveOrder marks an order rejected with the venue error message.
	RejectLiveOrder(ctx context.Context, orderID int64, message string) error
	// RecordLivePlacementFailure increments the bot failure counter and returns
	// the new count. Archived bots are left untouched.
	RecordLivePlacementFailure(ctx context.Context, botID int64, message string) (int, error)
	// LoadRiskLimits returns the admission limits for a bot.
	LoadRiskLimits(ctx context.Context, botID, userID int64) (int, decimal.Decimal)
	// ApplyLiveOrder stores an exchange order snapshot and applies any new fill
	// to inventory. It reports whether the fill was newly applied.
	ApplyLiveOrder(ctx context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) (bool, error)
	// ApplyLiveCancel stores a confirmed operator-cancel snapshot and sets the
	// operator-disarm marker in the same transaction.
	ApplyLiveCancel(ctx context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) (bool, error)
	// CloseMissingLiveOrder closes a local order the venue no longer knows.
	CloseMissingLiveOrder(ctx context.Context, orderID int64, gridLevelID *int64, status, state string) error
	// RunningLiveBotIDs returns live bots with status or open work to reconcile
	// at engine start.
	RunningLiveBotIDs(ctx context.Context) ([]int64, error)
	// OpenOrders returns the bot's pending/open/partially-filled orders.
	OpenOrders(ctx context.Context, botID int64) ([]Order, error)
}

// BuildLiveOrderChange derives the order update and optional fill balances from
// an exchange snapshot. The store calls it only after confirming the bot still
// exists, so an archived bot never runs inventory arithmetic.
func BuildLiveOrderChange(bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order) LiveOrderChange {
	delta := remote.FilledQuantity.Sub(previousFilled)
	if delta.IsNegative() {
		delta = decimal.Zero()
	}

	state := "open"
	switch remote.Status {
	case exchange.StatusFilled:
		state = "filled"
	case exchange.StatusCanceled, exchange.StatusRejected:
		state = "canceled"
	}

	change := LiveOrderChange{
		OrderID:         orderID,
		ExchangeOrderID: remote.ExchangeOrderID,
		Status:          string(remote.Status),
		FilledQuantity:  remote.FilledQuantity,
		Closed:          remote.Status == exchange.StatusFilled || remote.Status == exchange.StatusCanceled || remote.Status == exchange.StatusRejected,
		GridState:       state,
	}

	if !delta.IsPositive() {
		return change
	}

	price := remote.AveragePrice
	if !price.IsPositive() {
		price = remote.Price
	}

	fee := liveFillFee(price, delta, remote.FilledQuantity, bot.FeeRate, remote.Fee)

	fill := execution.Fill{
		ClientOrderID: remote.ClientOrderID,
		Side:          execution.Side(strings.ToLower(string(remote.Side))),
		Price:         price,
		Quantity:      delta,
		Fee:           fee,
		FeeCurrency:   remote.FeeCurrency,
		QuoteFee:      fee,
	}

	// Only a fee denominated in the quote asset reduces quote inventory. A
	// BNB/other-asset fee is recorded on the fill but not silently converted
	// into the quote balance at an invented price.
	quoteCurrency, err := symbolpkg.Quote(bot.Symbol)
	if err != nil {
		return LiveOrderChange{Err: err}
	}

	inventoryFill := fill
	if !strings.EqualFold(remote.FeeCurrency, quoteCurrency) {
		inventoryFill.QuoteFee = decimal.Zero()
	}

	newBase, newQuote, newAverage, newRealized, newFees, err := applyInventory(bot, inventoryFill)
	if err != nil {
		return LiveOrderChange{Err: err}
	}
	change.Fill = &LiveFill{
		ClientOrderID: remote.ClientOrderID,
		Exchange:      bot.Exchange,
		ExchangeID:    remote.ClientOrderID + "-" + remote.FilledQuantity.String(),
		Side:          string(fill.Side),
		Price:         fill.Price,
		Quantity:      fill.Quantity,
		Fee:           fill.Fee,
		FeeCurrency:   remote.FeeCurrency,
		Base:          newBase,
		Quote:         newQuote,
		AverageEntry:  newAverage,
		RealizedPnL:   newRealized,
		Fees:          newFees,
		BaseDelta:     newBase.Sub(bot.Base),
		QuoteDelta:    newQuote.Sub(bot.Quote),
	}

	return change
}

// WithLiveStore injects the live-execution store. Production main passes the
// postgres store; pool-only test construction installs the same store through
// the test export.
func WithLiveStore(store LiveStore) Option {
	return func(r *Runtime) { r.liveStore = store }
}
