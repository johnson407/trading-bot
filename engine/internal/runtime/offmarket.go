package runtime

import (
	"context"
	"fmt"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/gridguard"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

// guardOffMarketStart compares an initialized ladder's current center with the
// engine-recorded mark before a start or resume. A missing or stale mark skips
// the check because a long stop can legitimately move the market; the
// first-ladder guard still protects an uninitialized rebuild.
func (r *Runtime) guardOffMarketStart(ctx context.Context, bot *Bot) (bool, error) {
	center, initialized, ok, err := r.currentGridCenter(ctx, bot)
	if err != nil || !initialized || !ok {
		return false, err
	}

	mark := recentMark(bot.Settings)
	if mark == nil || !markIsFresh(bot, r.now()) {
		return false, nil
	}

	ratio, offScale := gridguard.OffScale(center, *mark)
	if !offScale {
		return false, nil
	}

	message := fmt.Sprintf(
		"Grid center %s is %sx the recent mark price %s. The bot was paused before placing orders; check the center price and quote asset.",
		center.String(), ratio.String(), mark.String(),
	)
	if err := r.pause(ctx, nil, bot, pauseCauseGridOffMarket, message, "", "risk.grid_off_market", "critical",
		map[string]any{
			"center_price": center.String(),
			"market_price": mark.String(),
			"ratio":        ratio.String(),
		}); err != nil {
		return false, err
	}

	return true, nil
}

// currentGridCenter reports the center of an initialized ladder. It prefers
// the active grid's center so a trailing grid that legitimately recentered is
// not compared with its original config center. Uninitialized state (a fresh
// bot or a strategy reset) is not an initialized ladder: the first-ladder
// guard handles it with the tick price, before any grid row exists.
func (r *Runtime) currentGridCenter(ctx context.Context, bot *Bot) (decimal.Decimal, bool, bool, error) {
	state, config, err := r.loadStrategy(ctx, bot)
	if err != nil {
		return decimal.Zero(), false, false, err
	}
	if state.IsNew() {
		return decimal.Zero(), false, false, nil
	}

	active, err := r.activeGrid(ctx, bot.ID)
	if err != nil {
		return decimal.Zero(), true, false, err
	}
	if active != nil && active.Center.IsPositive() {
		return active.Center, true, true, nil
	}

	center, ok := configuredCenter(config)

	return center, true, ok, nil
}

func configuredCenter(config strategy.Config) (decimal.Decimal, bool) {
	if !config.Has("center_price") {
		return decimal.Zero(), false
	}

	center, err := config.Decimal("center_price", nil)
	if err != nil || !center.IsPositive() {
		return decimal.Zero(), false
	}

	return center, true
}

// markIsFresh uses the timestamp written with settings.mark_price. A start
// refreshes last_successful_tick_at without refreshing the mark, so the
// successful-tick time cannot stand in for the mark's age.
func markIsFresh(bot *Bot, now time.Time) bool {
	raw, ok := bot.Settings["mark_price_at"].(string)
	if !ok || raw == "" {
		return false
	}

	recordedAt, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return false
	}

	return now.Sub(recordedAt) <= staleThreshold(bot.TickInterval)
}
