package exchange

import "context"

// GuardedClient refuses order placement when the live gate is closed. Reading
// orders and canceling stay available so a closed gate can reconcile fills and
// remove resting orders; it must never be the reason a real order is left
// working. Nothing here can fall through to paper.
type GuardedClient struct {
	Enabled bool
	Client  Client
}

func (g GuardedClient) Exchange() string {
	if g.Client == nil {
		return ""
	}

	return g.Client.Exchange()
}

func (g GuardedClient) PlaceLimit(ctx context.Context, request PlaceRequest) (Order, error) {
	if !g.Enabled {
		return Order{}, ErrLiveDisabled
	}

	return g.Client.PlaceLimit(ctx, request)
}

func (g GuardedClient) Cancel(ctx context.Context, symbol, exchangeOrderID, clientOrderID string) (Order, error) {
	// Cancellation stays available when the gate closes: pausing a live bot
	// must be able to remove its resting orders. It never places anything.
	if g.Client == nil {
		return Order{}, ErrLiveDisabled
	}

	return g.Client.Cancel(ctx, symbol, exchangeOrderID, clientOrderID)
}

func (g GuardedClient) Order(ctx context.Context, symbol, exchangeOrderID string) (Order, error) {
	if g.Client == nil {
		return Order{}, ErrLiveDisabled
	}

	return g.Client.Order(ctx, symbol, exchangeOrderID)
}

func (g GuardedClient) OrderByClientID(ctx context.Context, symbol, clientOrderID string) (Order, error) {
	if g.Client == nil {
		return Order{}, ErrLiveDisabled
	}

	return g.Client.OrderByClientID(ctx, symbol, clientOrderID)
}

func (g GuardedClient) OpenOrders(ctx context.Context, symbol string) ([]Order, error) {
	if g.Client == nil {
		return nil, ErrLiveDisabled
	}

	return g.Client.OpenOrders(ctx, symbol)
}

func (g GuardedClient) OrderTrades(ctx context.Context, symbol, exchangeOrderID string) ([]Trade, error) {
	if g.Client == nil {
		return nil, ErrLiveDisabled
	}

	return g.Client.OrderTrades(ctx, symbol, exchangeOrderID)
}

func (g GuardedClient) Rules(ctx context.Context, symbol string) (Rules, error) {
	if g.Client == nil {
		return Rules{}, ErrLiveDisabled
	}

	return g.Client.Rules(ctx, symbol)
}

func (g GuardedClient) Balances(ctx context.Context) ([]Balance, error) {
	if g.Client == nil {
		return nil, ErrLiveDisabled
	}

	return g.Client.Balances(ctx)
}
