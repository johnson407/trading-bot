package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
	symbolpkg "github.com/johnson407/trading-bot/engine/internal/symbol"
)

// ErrLegacyFillConflict reports an order that already has legacy synthetic fill
// rows and now receives venue trade fills. Applying both identifier schemes
// would double-count inventory, so the caller must fail closed.
var ErrLegacyFillConflict = errors.New("legacy synthetic fill conflicts with venue trade fills")

// LiveTradeFillID builds the deterministic order-scoped fill identifier used
// for venue trade rows.
func LiveTradeFillID(clientOrderID, tradeID string) string {
	return clientOrderID + "-trade-" + tradeID
}

func liveTradeFillID(clientOrderID, tradeID string) string {
	return LiveTradeFillID(clientOrderID, tradeID)
}

// LiveOrderChange is an exchange order snapshot plus the optional fills,
// inventory, and ledger values that accompany newly filled quantities.
type LiveOrderChange struct {
	OrderID         int64
	ExchangeOrderID string
	Status          string
	FilledQuantity  decimal.Decimal
	Closed          bool
	GridState       string
	Fills           []*LiveFill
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
	// TouchPendingOrder refreshes a retried intent and updates its quantity.
	TouchPendingOrder(ctx context.Context, orderID int64, quantity decimal.Decimal) error
	// RejectLiveOrder marks an order rejected with the venue error message.
	RejectLiveOrder(ctx context.Context, orderID int64, message string) error
	// RecordLivePlacementFailure increments the bot failure counter and returns
	// the new count. Archived bots are left untouched.
	RecordLivePlacementFailure(ctx context.Context, botID int64, message string) (int, error)
	// LoadRiskLimits returns the admission limits for a bot.
	LoadRiskLimits(ctx context.Context, botID, userID int64) (int, decimal.Decimal)
	// ApplyLiveOrder stores an exchange order snapshot and applies any new venue
	// trade fills to inventory. It reports whether a fill was newly applied.
	ApplyLiveOrder(ctx context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error)
	// ApplyLiveCancel stores a confirmed operator-cancel snapshot and sets the
	// operator-disarm marker in the same transaction.
	ApplyLiveCancel(ctx context.Context, bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) (bool, error)
	// CloseMissingLiveOrder closes a local order the venue no longer knows.
	CloseMissingLiveOrder(ctx context.Context, orderID int64, gridLevelID *int64, status, state string) error
	// RunningLiveBotIDs returns live bots with status or open work to reconcile
	// at engine start.
	RunningLiveBotIDs(ctx context.Context) ([]int64, error)
	// OpenOrders returns the bot's pending/open/partially-filled orders.
	OpenOrders(ctx context.Context, botID int64) ([]Order, error)
}

// BuildLiveOrderChange derives the order update and fill balances from an
// exchange snapshot plus the order's venue trades. The store calls it only
// after confirming the bot still exists, so an archived bot never runs
// inventory arithmetic.
func BuildLiveOrderChange(bot *Bot, orderID int64, previousFilled decimal.Decimal, remote exchange.Order, trades []exchange.Trade) LiveOrderChange {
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
	if len(trades) == 0 {
		change.Err = fmt.Errorf("no venue trades for order %s with newly filled quantity %s", remote.ClientOrderID, delta.String())

		return change
	}
	seenTradeIDs := make(map[string]struct{}, len(trades))
	for _, trade := range trades {
		tradeID := strings.TrimSpace(trade.TradeID)
		if tradeID == "" {
			change.Err = fmt.Errorf("venue trade for order %s is missing an ID", remote.ClientOrderID)

			return change
		}
		if _, duplicate := seenTradeIDs[tradeID]; duplicate {
			change.Err = fmt.Errorf("duplicate venue trade ID %q for order %s", tradeID, remote.ClientOrderID)

			return change
		}
		seenTradeIDs[tradeID] = struct{}{}
		if !trade.Quantity.IsPositive() {
			change.Err = fmt.Errorf("venue trade %s for order %s has non-positive quantity %s", tradeID, remote.ClientOrderID, trade.Quantity.String())

			return change
		}
		if trade.OrderID != "" && remote.ExchangeOrderID != "" && trade.OrderID != remote.ExchangeOrderID {
			change.Err = fmt.Errorf("venue trade %s belongs to order %s, not %s", tradeID, trade.OrderID, remote.ExchangeOrderID)

			return change
		}
		if trade.Side != "" && remote.Side != "" && trade.Side != remote.Side {
			change.Err = fmt.Errorf("venue trade %s side %s conflicts with order side %s", tradeID, trade.Side, remote.Side)

			return change
		}
		if remote.Side == "" && trade.Side == "" {
			change.Err = fmt.Errorf("venue trade %s for order %s is missing a side", tradeID, remote.ClientOrderID)

			return change
		}
	}

	baseCurrency, err := symbolpkg.Base(bot.Symbol)
	if err != nil {
		return LiveOrderChange{Err: err}
	}
	quoteCurrency, err := symbolpkg.Quote(bot.Symbol)
	if err != nil {
		return LiveOrderChange{Err: err}
	}

	portfolio := execution.Portfolio{
		Base:         liveDecimal(bot.Base),
		Quote:        liveDecimal(bot.Quote),
		AverageEntry: liveDecimal(bot.AverageEntry),
		RealizedPnL:  liveDecimal(bot.Realized),
		Fees:         liveDecimal(bot.Fees),
	}

	for _, trade := range trades {
		price := trade.Price
		if !price.IsPositive() {
			price = remote.AveragePrice
		}
		if !price.IsPositive() {
			price = remote.Price
		}

		fee, feeCurrency := tradeFee(bot, remote, trade, price, quoteCurrency)
		quoteFee := decimal.Zero()
		baseFee := decimal.Zero()
		switch {
		case feeCurrency != "" && strings.EqualFold(feeCurrency, quoteCurrency):
			quoteFee = fee
		case feeCurrency != "" && strings.EqualFold(feeCurrency, baseCurrency):
			baseFee = fee
		}

		side := remote.Side
		if side == "" {
			side = trade.Side
		}
		fill := execution.Fill{
			ClientOrderID: remote.ClientOrderID,
			Side:          execution.Side(strings.ToLower(string(side))),
			Price:         price,
			Quantity:      trade.Quantity,
			Fee:           fee,
			FeeCurrency:   feeCurrency,
			QuoteFee:      quoteFee,
			BaseFee:       baseFee,
		}

		baseBefore, quoteBefore := portfolio.Base, portfolio.Quote
		if err := portfolio.Apply(fill); err != nil {
			return LiveOrderChange{Err: err}
		}

		change.Fills = append(change.Fills, &LiveFill{
			ClientOrderID: remote.ClientOrderID,
			Exchange:      bot.Exchange,
			ExchangeID:    remote.ClientOrderID + "-trade-" + trade.TradeID,
			Side:          string(fill.Side),
			Price:         fill.Price,
			Quantity:      fill.Quantity,
			Fee:           fill.Fee,
			FeeCurrency:   feeCurrency,
			Base:          portfolio.Base,
			Quote:         portfolio.Quote,
			AverageEntry:  portfolio.AverageEntry,
			RealizedPnL:   portfolio.RealizedPnL,
			Fees:          portfolio.Fees,
			BaseDelta:     portfolio.Base.Sub(baseBefore),
			QuoteDelta:    portfolio.Quote.Sub(quoteBefore),
		})
	}

	return change
}

func liveDecimal(value decimal.Decimal) decimal.Decimal {
	if value.IsZero() {
		return decimal.Zero()
	}

	return value
}

func tradeFee(bot *Bot, remote exchange.Order, trade exchange.Trade, price decimal.Decimal, quoteCurrency string) (decimal.Decimal, string) {
	if trade.Fee != nil {
		return *trade.Fee, trade.FeeCurrency
	}
	if remote.Fee != nil && remote.FilledQuantity.IsPositive() {
		return liveFillFee(price, trade.Quantity, remote.FilledQuantity, bot.FeeRate, remote.Fee), remote.FeeCurrency
	}

	return price.Mul(trade.Quantity).Mul(bot.FeeRate), quoteCurrency
}

// WithLiveStore injects the live-execution store. Production main passes the
// postgres store; pool-only test construction installs the same store through
// the test export.
func WithLiveStore(store LiveStore) Option {
	return func(r *Runtime) { r.liveStore = store }
}
