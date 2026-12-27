package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bytes"
	"github.com/jackc/pgx/v5"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/execution"
	"github.com/johnson407/trading-bot/engine/internal/gridguard"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
	symbolpkg "github.com/johnson407/trading-bot/engine/internal/symbol"
)

// TickBot evaluates one bot once. It serializes with control commands for the
// same bot, so a stop or kill switch cannot interleave with order placement.
func (r *Runtime) TickBot(ctx context.Context, botID int64) error {
	if r.ticker != nil {
		return r.ticker.TickBot(ctx, botID)
	}

	return r.withBotLock(ctx, botID, func(ctx context.Context) error {
		return r.tickBot(ctx, botID)
	})
}

type tickStats struct {
	botID         int64
	userID        int64
	correlationID string
	startedAt     time.Time
	outcome       string
	pauseCause    string
	failureType   string

	ordersPlaced   int
	ordersCanceled int
	paperFills     int
	liveFills      int
	gridsCreated   int
	gridsMatched   int
	gridsReplaced  int
	levelsCreated  int
	levelsMatched  int
	levelsReplaced int
	crossedIntents int
	crossedSamples []map[string]any
}

func newTickStats(botID int64, start time.Time) *tickStats {
	return &tickStats{
		botID:         botID,
		correlationID: fmt.Sprintf("tick-%d-%d", botID, start.UnixNano()),
		startedAt:     start,
	}
}

type tickStatsKey struct{}

func withTickStats(ctx context.Context, stats *tickStats) context.Context {
	return context.WithValue(ctx, tickStatsKey{}, stats)
}

func tickCorrelation(ctx context.Context) string {
	stats, _ := ctx.Value(tickStatsKey{}).(*tickStats)
	if stats != nil {
		return stats.correlationID
	}

	return ""
}

func withTickCorrelation(ctx context.Context, fields map[string]any) map[string]any {
	correlationID := tickCorrelation(ctx)
	if correlationID == "" {
		return fields
	}
	if fields == nil {
		fields = make(map[string]any, 1)
	}
	if _, exists := fields["correlation_id"]; exists {
		return fields
	}
	correlated := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		correlated[key] = value
	}
	correlated["correlation_id"] = correlationID

	return correlated
}

func (s *tickStats) markPaused() {
	if s == nil || s.outcome == "failed" || s.outcome == "panicked" {
		return
	}
	s.outcome = "paused"
}

func (s *tickStats) markFailed(cause error) {
	if s == nil || s.outcome == "panicked" {
		return
	}
	s.outcome = "failed"
	if cause != nil {
		s.failureType = fmt.Sprintf("%T", cause)
	}
}

func (s *tickStats) addGridCreated(levels int) {
	if s == nil {
		return
	}
	s.gridsCreated++
	s.levelsCreated += levels
}

func (s *tickStats) addGridMatched(levels int) {
	if s == nil {
		return
	}
	s.gridsMatched++
	s.levelsMatched += levels
}

func (s *tickStats) addGridReplaced(levels int) {
	if s == nil {
		return
	}
	s.gridsReplaced++
	s.levelsReplaced += levels
}

func (s *tickStats) addCrossedIntent(intent strategy.OrderIntent, market decimal.Decimal) {
	if s == nil {
		return
	}

	s.crossedIntents++
	if len(s.crossedSamples) < 5 {
		s.crossedSamples = append(s.crossedSamples, map[string]any{
			"side":   string(intent.Side),
			"limit":  intent.Price.String(),
			"market": market.String(),
		})
	}
}

func (s *tickStats) log(r *Runtime) {
	if s == nil {
		return
	}
	if s.outcome == "" {
		s.outcome = "completed"
	}
	args := []any{
		"bot_id", s.botID,
		"correlation_id", s.correlationID,
		"outcome", s.outcome,
		"duration_ms", r.now().Sub(s.startedAt).Milliseconds(),
		"orders_placed", s.ordersPlaced,
		"orders_canceled", s.ordersCanceled,
		"paper_fills", s.paperFills,
		"live_fills", s.liveFills,
		"grids_created", s.gridsCreated,
		"grids_matched", s.gridsMatched,
		"grids_replaced", s.gridsReplaced,
		"levels_created", s.levelsCreated,
		"levels_matched", s.levelsMatched,
		"levels_replaced", s.levelsReplaced,
		"crossed_intents", s.crossedIntents,
	}
	if s.pauseCause != "" {
		args = append(args, "pause_cause", s.pauseCause)
	}
	if s.failureType != "" {
		args = append(args, "failure_type", s.failureType)
	}
	r.logger.Info("bot tick completed", args...)
}

func (s *tickStats) finish(r *Runtime, recovered any, retErr error) {
	if recovered != nil {
		s.outcome = "panicked"
		s.log(r)
		panic(recovered)
	}
	if s.outcome == "" {
		if retErr != nil {
			s.markFailed(retErr)
		} else {
			s.outcome = "completed"
		}
	}
	s.log(r)
}

func (r *Runtime) tickBot(ctx context.Context, botID int64) (retErr error) {
	var (
		bot      *Bot
		snapshot *TickSnapshot
		err      error
	)
	if r.tickStore != nil {
		loaded, loadErr := r.tickStore.LoadTick(ctx, botID)
		if loadErr != nil {
			if errors.Is(loadErr, ErrTickNotFound) {
				return nil
			}
			return loadErr
		}
		snapshot = &loaded
		bot = &loaded.Bot
	} else {
		bot, err = r.loadBot(ctx, botID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
	}
	if bot.Status != "running" {
		return nil
	}

	if bot.ReconcilePending {
		if err := r.reconcileRunningPaper(ctx, bot); err != nil {
			return err
		}

		return nil
	}

	tickStart := r.now()
	tag, err := r.db.Exec(ctx,
		`UPDATE bots SET last_tick_at = $2, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`,
		bot.ID, tickStart,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	stats := newTickStats(bot.ID, tickStart)
	stats.userID = bot.UserID
	ctx = withTickStats(ctx, stats)
	defer func() { stats.finish(r, recover(), retErr) }()
	defer func() { r.flushCrossedIntents(ctx, stats) }()

	if bot.live() && !r.liveTrading {
		return r.pause(ctx, stats, bot, pauseCauseLiveGate, liveDisabledMessage, "bot.live_trading_disabled", "risk.live_trading_disabled", "critical")
	}

	// Apply exchange fills before the exit guard and daily-loss checks so a fill
	// that happened since the last tick informs those gates immediately.
	// Reconcile only reads/cancels; it never places an order.
	if bot.live() {
		if err := r.syncLiveOrdersLocked(ctx, bot, false); err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
	}

	if r.market == nil {
		return r.tickFailure(ctx, stats, bot, fmt.Errorf("no public market price source is configured"))
	}

	price, err := r.market.Last(ctx, bot.Exchange, bot.Symbol)
	if err != nil {
		return r.tickFailure(ctx, stats, bot, err)
	}
	if !price.IsPositive() {
		return r.tickFailure(ctx, stats, bot, fmt.Errorf("public market price was not positive"))
	}

	bot = r.rememberPrice(ctx, bot, price)
	if bot == nil {
		return nil
	}

	exitRules := execution.NewExitRules(bot.StopLossPercent, bot.TakeProfitPercent, bot.RangeLow, bot.RangeHigh)
	risk := execution.CheckRisk(execution.RiskState{
		MarkPrice:     price,
		AverageEntry:  bot.AverageEntry,
		BaseInventory: bot.Base,
	}, execution.RiskLimits{ExitRules: exitRules, SkipDailyLoss: true})

	accountLoss := false
	if risk.Action == execution.RiskNone {
		limit, loss, account, err := r.dailyLoss(ctx, bot, price, snapshot)
		if err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
		accountLoss = account
		suppliedLoss := loss
		risk = execution.CheckRisk(execution.RiskState{DailyLoss: &suppliedLoss}, execution.RiskLimits{DailyLossLimit: limit})
	}

	if risk.Action != execution.RiskNone {
		cause := pauseCauseProtectiveExit
		pauseReason := "bot.exit_guard_triggered"
		eventType := risk.Reason
		message := fmt.Sprintf("Daily loss limit reached (%s). Bot paused and open orders canceled.", risk.Loss.String())
		severity := "warning"
		if risk.Signal != nil {
			cause = pauseCauseProtectiveExit
			pauseReason = "bot.exit_guard_triggered"
			eventType = risk.Signal.RiskEventType()
			message = fmt.Sprintf("%s triggered at %s (threshold %s). Bot paused and open orders canceled.", risk.Signal.Label(), risk.Signal.MarkPrice, risk.Signal.Threshold)
		} else {
			cause = pauseCauseDailyLoss
			pauseReason = "bot.daily_loss_paused"
			eventType = "risk.daily_loss_limit"
			severity = "critical"
			if accountLoss {
				message = fmt.Sprintf("Account daily loss limit reached (%s). Bot paused and open orders canceled.", risk.Loss.String())
			}
		}
		if err := r.pause(ctx, stats, bot, cause, message, pauseReason, eventType, severity); err != nil {
			return err
		}
		if accountLoss {
			r.pauseOtherBots(ctx, bot.UserID, bot.ID, message)
		}
		return nil
	}

	var state strategy.State
	var config strategy.Config
	if snapshot != nil {
		state, config, err = decodeStrategyConfig(bot.StrategyKey, snapshot.StrategyConfig)
	} else {
		state, config, err = r.loadStrategy(ctx, bot)
	}
	if err != nil {
		return r.tickFailure(ctx, stats, bot, err)
	}

	// A fresh bot or a strategy reset has no persisted state. Refuse its first
	// ladder before syncGrid, placement, or state persistence so the pause path
	// creates no grid or order rows.
	if state.IsNew() {
		if center, ok := configuredCenter(config); ok {
			if ratio, offScale := gridguard.OffScale(center, price); offScale {
				message := fmt.Sprintf(
					"Grid center %s is %sx the market price %s. The bot was paused before placing orders; check the center price and quote asset.",
					center.String(), ratio.String(), price.String(),
				)
				return r.pause(ctx, stats, bot, pauseCauseGridOffMarket, message, "", "risk.grid_off_market", "critical",
					map[string]any{
						"center_price": center.String(),
						"market_price": price.String(),
						"ratio":        ratio.String(),
					})
			}
		}
	}
	stateBefore := state

	var active *gridState
	if snapshot != nil {
		active = snapshot.Grid
	} else {
		active, err = r.activeGrid(ctx, bot.ID)
		if err != nil {
			return err
		}
	}
	if bot.live() {
		state = r.normalizeLiveDisarmState(ctx, bot, state, active)
	}

	impl, err := resolveStrategy(bot.StrategyKey)
	if err != nil {
		return r.tickFailure(ctx, stats, bot, err)
	}

	market := strategy.MarketSnapshot{
		Price: price, RecentPrices: recentPrices(bot.Settings), Timestamp: &tickStart,
	}

	// Reconciliation applies live inventory; OnFill applies the same fill to
	// strategy state (disarmed levels, martingale sizing). Without this the
	// strategy would re-emit a level that just filled.
	var liveApplied []int64
	var liveStop bool
	if bot.live() {
		state, liveApplied, liveStop, err = r.applyLiveFills(ctx, bot, impl, config, market, state)
		if err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
	}

	var open []openOrder
	if snapshot != nil {
		open = snapshot.OpenOrders
	} else {
		open, err = r.openOrders(ctx, bot.ID)
		if err != nil {
			return err
		}
	}
	input := strategy.Input{Market: market, Bot: bot.snapshot(open), Config: config, State: state}

	decision, err := r.decide(ctx, impl, input)
	if err != nil {
		return r.tickFailure(ctx, stats, bot, err)
	}
	decision.Stop = decision.Stop || liveStop

	gridAfter, replaced, err := r.syncGrid(ctx, bot, decision.Levels, active, stats)
	if err != nil {
		return err
	}

	if replaced {
		refreshed, err := r.openOrders(ctx, bot.ID)
		if err != nil {
			return err
		}
		input = input.WithBot(bot.snapshot(refreshed)).WithState(decision.State)
		second, err := impl.OnTick(input)
		if err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
		decision.State = second.State
		if len(second.Orders) > 0 {
			decision.Orders = second.Orders
		}
		gridAfter, _, err = r.syncGrid(ctx, bot, second.Levels, gridAfter, stats)
		if err != nil {
			return err
		}
	}

	if err := r.applyCancels(ctx, bot, impl, &decision.State, decision.CancelClientOrderIDs, stats); err != nil {
		return err
	}

	if gridAfter != nil {
		current, err := r.loadBot(ctx, bot.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		if current.Status != "running" || current.DesiredStatus != "running" {
			return nil
		}

		placed, err := r.placeOrders(ctx, bot, gridAfter, decision.Orders,
			ordersFromSnapshot(snapshot, !replaced && !bot.live() && stats.ordersPlaced == 0 && stats.ordersCanceled == 0),
			limitsFromSnapshot(snapshot))
		if err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
		stats.ordersPlaced += placed
	}

	var fills []appliedFill
	if bot.live() {
		// Live fills are applied by syncLiveOrders before the strategy decision.
		fills = nil
	} else {
		fills, err = r.processPaperFills(ctx, bot, gridAfter, tickStart,
			ordersFromSnapshot(snapshot, !replaced && stats.ordersPlaced == 0 && stats.ordersCanceled == 0))
		if err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
		stats.paperFills += len(fills)
	}

	for _, fill := range fills {
		refreshed, err := r.loadBot(ctx, bot.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		orders, err := r.openOrders(ctx, bot.ID)
		if err != nil {
			return err
		}
		fillDecision, err := impl.OnFill(input.WithBot(refreshed.snapshot(orders)).WithState(decision.State), strategy.ExecutionFillEvent(execution.Fill{
			ClientOrderID: fill.ClientOrderID,
			Side:          execution.Side(fill.Side),
			Price:         fill.Price,
			Quantity:      fill.Quantity,
			Fee:           fill.Fee,
			LevelSequence: fill.Sequence,
		}, fill.OrderPrice))
		if err != nil {
			return r.tickFailure(ctx, stats, refreshed, err)
		}
		decision.State = fillDecision.State
		if gridState, _, err := r.syncGrid(ctx, refreshed, fillDecision.Levels, gridAfter, stats); err != nil {
			return err
		} else if gridState != nil {
			gridAfter = gridState
			placed, err := r.placeOrders(ctx, refreshed, gridState, fillDecision.Orders, nil, limitsFromSnapshot(snapshot))
			if err != nil {
				return err
			}
			stats.ordersPlaced += placed
		}
	}

	if decision.Stop || impl.ShouldStop(input.WithState(decision.State)) {
		return r.pause(ctx, stats, bot, pauseCauseStrategyStop, "The strategy requested that the bot stop.", "bot.strategy_stop", "", "warning")
	}

	if len(liveApplied) > 0 || !sameStrategyState(stateBefore, decision.State) {
		if err := r.persistStrategy(ctx, bot.ID, decision.State, liveApplied); err != nil {
			return r.tickFailure(ctx, stats, bot, err)
		}
	}

	tag, err = r.db.Exec(ctx,
		`UPDATE bots SET last_successful_tick_at = now(), last_error = NULL, consecutive_failures = 0, updated_at = now()
		 WHERE id = $1 AND deleted_at IS NULL`,
		bot.ID,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return nil
	}

	return nil
}

func (r *Runtime) decide(ctx context.Context, impl strategy.Strategy, input strategy.Input) (strategy.Decision, error) {
	return impl.OnTick(input)
}

func (r *Runtime) tickFailure(ctx context.Context, stats *tickStats, bot *Bot, cause error) error {
	if stats != nil {
		stats.markFailed(cause)
	}

	message := cause.Error()
	runes := []rune(message)
	if len(runes) > 500 {
		message = string(runes[:497]) + "..."
	}
	var failures int
	err := r.db.QueryRow(ctx,
		`UPDATE bots SET last_error = $2, consecutive_failures = consecutive_failures + 1, updated_at = now()
		 WHERE id = $1 AND deleted_at IS NULL RETURNING consecutive_failures`,
		bot.ID, message,
	).Scan(&failures)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if failures >= 3 {
		return r.pause(ctx, stats, bot, pauseCauseTickFailure, "Bot paused after 3 consecutive tick failures: "+message, "exchange.failure_threshold", "exchange.failure_threshold", "critical")
	}
	return nil
}

func (r *Runtime) rememberPrice(ctx context.Context, bot *Bot, price decimal.Decimal) *Bot {
	prices := recentPrices(bot.Settings)
	prices = append(prices, price)
	if len(prices) > 30 {
		prices = prices[len(prices)-30:]
	}

	raw := make([]string, 0, len(prices))
	for _, value := range prices {
		raw = append(raw, value.String())
	}
	bot.Settings["mark_price"] = price.String()
	bot.Settings["mark_price_at"] = r.now().UTC().Format(time.RFC3339Nano)
	bot.Settings["recent_prices"] = raw

	encoded, _ := json.Marshal(bot.Settings)
	tag, err := r.db.Exec(ctx,
		`UPDATE bots SET settings = $2::jsonb, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`,
		bot.ID, string(encoded),
	)
	if err != nil {
		r.logger.Error("persist market settings failed", "bot_id", bot.ID)
		return nil
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	return bot
}

func recentPrices(settings map[string]any) []decimal.Decimal {
	raw, ok := settings["recent_prices"]
	if !ok {
		return nil
	}

	var values []any
	switch typed := raw.(type) {
	case []any:
		values = typed
	case []string:
		values = make([]any, 0, len(typed))
		for _, value := range typed {
			values = append(values, value)
		}
	default:
		return nil
	}

	prices := make([]decimal.Decimal, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			if parsed, err := decimal.Parse(text); err == nil {
				prices = append(prices, parsed)
			}
		}
	}
	return prices
}

func divOr(a, b decimal.Decimal) decimal.Decimal {
	value, err := a.Div(b)
	if err != nil {
		return decimal.Zero()
	}
	return value
}

func (r *Runtime) dailyLoss(ctx context.Context, bot *Bot, mark decimal.Decimal, snapshot *TickSnapshot) (decimal.Decimal, decimal.Decimal, bool, error) {
	limitRaw := defaultDailyLoss
	accountRow := false
	userLimitRaw := defaultDailyLoss
	userBaselineRaw := "0"
	var dayStart *time.Time
	var err error
	if snapshot == nil {
		err = r.db.QueryRow(ctx,
			`SELECT COALESCE(
			(SELECT daily_loss_limit::text FROM risk_limits
			 WHERE bot_id = $1 AND daily_loss_limit IS NOT NULL
			 ORDER BY id DESC LIMIT 1),
			(SELECT daily_loss_limit::text FROM risk_limits
			 WHERE user_id = $2 AND scope = 'user' AND bot_id IS NULL AND daily_loss_limit IS NOT NULL
			 ORDER BY id DESC LIMIT 1),
			$3::text
		)`,
			bot.ID, bot.UserID, defaultDailyLoss,
		).Scan(&limitRaw)
		if err != nil {
			return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("load daily loss limit: %w", err)
		}
	} else {
		limitRaw = snapshot.RiskLimits.DailyLossLimit.String()
		accountRow = snapshot.AccountRisk.DailyLossLimit.IsPositive()
		if accountRow {
			userLimitRaw = snapshot.AccountRisk.DailyLossLimit.String()
			userBaselineRaw = snapshot.AccountRisk.DayStartRealizedPnL.String()
			if !snapshot.AccountRisk.DayStart.IsZero() {
				start := snapshot.AccountRisk.DayStart
				dayStart = &start
			}
		}
	}

	now := r.now().UTC()
	today := now.Format("2006-01-02")
	baseline := decimal.Zero()
	stored, _ := bot.Settings["daily_loss_baseline"].(map[string]any)
	if stored != nil && fmt.Sprint(stored["day"]) == today {
		baseline = mustDecimal(fmt.Sprint(stored["realized"]))
	} else {
		baseline = bot.Realized
		previous, hadPrevious := bot.Settings["daily_loss_baseline"]
		bot.Settings["daily_loss_baseline"] = map[string]any{"day": today, "realized": bot.Realized.String()}
		if err := r.persistSettings(ctx, bot); err != nil {
			if hadPrevious {
				bot.Settings["daily_loss_baseline"] = previous
			} else {
				delete(bot.Settings, "daily_loss_baseline")
			}
			return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("persist daily loss baseline: %w", err)
		}
	}

	loss := dailyLossValue(bot, baseline, mark)

	// Account-wide loss uses the same UTC-day baseline and evaluates every
	// user bot, not only the bot being ticked. Archived bots are intentionally
	// included: their realized P&L and residual inventory remain part of the
	// account's exposure even though their own risk rules no longer run.
	if snapshot == nil {
		accountRow = true
		err = r.db.QueryRow(ctx,
			`SELECT COALESCE(daily_loss_limit::text, $2), day_start, COALESCE(day_start_realized_pnl::text, '0')
			 FROM risk_limits WHERE user_id = $1 AND scope = 'user' AND bot_id IS NULL
			 ORDER BY id DESC LIMIT 1`,
			bot.UserID, defaultDailyLoss,
		).Scan(&userLimitRaw, &dayStart, &userBaselineRaw)
		if errors.Is(err, pgx.ErrNoRows) {
			accountRow = false
		} else if err != nil {
			return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("load account daily loss limit and baseline: %w", err)
		}
	}

	if accountRow && (dayStart == nil || dayStart.UTC().Format("2006-01-02") != today) {
		realized, err := r.accountRealizedPNL(ctx, bot.UserID)
		if err != nil {
			return decimal.Zero(), decimal.Zero(), false, err
		}
		userBaselineRaw = realized.String()
		if _, err := r.db.Exec(ctx,
			`UPDATE risk_limits SET day_start = $3, day_start_realized_pnl = $2, updated_at = now()
			 WHERE user_id = $1 AND scope = 'user' AND bot_id IS NULL
			   AND (day_start IS NULL OR day_start::date <> $4::date)`,
			bot.UserID, userBaselineRaw, now, today,
		); err != nil {
			return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("persist account daily loss baseline: %w", err)
		}
	} else if !accountRow {
		// With no account-scope row there is nowhere to persist a baseline.
		// Use the current realized total for this tick so historical P&L is
		// not counted as today's account loss.
		realized, err := r.accountRealizedPNL(ctx, bot.UserID)
		if err != nil {
			return decimal.Zero(), decimal.Zero(), false, err
		}
		userBaselineRaw = realized.String()
	}

	rows, err := r.db.Query(ctx,
		`SELECT realized_pnl::text, base_inventory::text, average_entry_price::text, settings
		 FROM bots WHERE user_id = $1`, bot.UserID,
	)
	if err != nil {
		return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("load account daily loss exposure: %w", err)
	}
	defer rows.Close()

	userLoss := decimal.Zero()
	userBaseline := mustDecimal(userBaselineRaw)
	total := decimal.Zero()
	for rows.Next() {
		var realizedRaw, baseRaw, averageRaw string
		var settings []byte
		if err := rows.Scan(&realizedRaw, &baseRaw, &averageRaw, &settings); err != nil {
			return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("scan account daily loss exposure: %w", err)
		}
		total = total.Add(mustDecimal(realizedRaw))
		var values map[string]any
		_ = json.Unmarshal(settings, &values)
		if parsed := recentMark(values); parsed != nil {
			total = total.Add(unrealized(mustDecimal(baseRaw), mustDecimal(averageRaw), *parsed))
		}
	}
	if err := rows.Err(); err != nil {
		return decimal.Zero(), decimal.Zero(), false, fmt.Errorf("read account daily loss exposure: %w", err)
	}
	total = total.Sub(userBaseline)
	if total.IsNegative() {
		userLoss = total.Abs()
	}

	userLimit := mustDecimal(userLimitRaw)
	if userLoss.GreaterThanOrEqual(userLimit) {
		return userLimit, userLoss, true, nil
	}

	return mustDecimal(limitRaw), loss, false, nil
}

func dailyLossValue(bot *Bot, baseline, mark decimal.Decimal) decimal.Decimal {
	pnl := bot.Realized.Sub(baseline).Add(unrealized(bot.Base, bot.AverageEntry, mark))
	if pnl.IsNegative() {
		return pnl.Abs()
	}
	return decimal.Zero()
}

func unrealized(base, average, mark decimal.Decimal) decimal.Decimal {
	if base.IsPositive() && average.IsPositive() {
		return mark.Sub(average).Mul(base)
	}
	return decimal.Zero()
}

func recentMark(settings map[string]any) *decimal.Decimal {
	raw, ok := settings["mark_price"].(string)
	if !ok {
		return nil
	}
	value, err := decimal.Parse(raw)
	if err != nil || !value.IsPositive() {
		return nil
	}
	return &value
}

// accountRealizedPNL sums realized P&L for every user bot. Archived bots are
// intentionally included: their realized P&L remains part of the account's
// exposure even though their own risk rules no longer run.
func (r *Runtime) accountRealizedPNL(ctx context.Context, userID int64) (decimal.Decimal, error) {
	rows, err := r.db.Query(ctx, `SELECT realized_pnl::text FROM bots WHERE user_id = $1`, userID)
	if err != nil {
		return decimal.Zero(), fmt.Errorf("load account realized pnl: %w", err)
	}
	defer rows.Close()

	total := decimal.Zero()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return decimal.Zero(), fmt.Errorf("scan account realized pnl: %w", err)
		}
		total = total.Add(mustDecimal(raw))
	}
	if err := rows.Err(); err != nil {
		return decimal.Zero(), fmt.Errorf("read account realized pnl: %w", err)
	}

	return total, nil
}

func (r *Runtime) persistSettings(ctx context.Context, bot *Bot) error {
	encoded, err := json.Marshal(bot.Settings)
	if err != nil {
		return fmt.Errorf("encode bot settings: %w", err)
	}
	if _, err := r.db.Exec(ctx, `UPDATE bots SET settings = $2::jsonb, updated_at = now() WHERE id = $1 AND deleted_at IS NULL`, bot.ID, string(encoded)); err != nil {
		return fmt.Errorf("persist bot settings: %w", err)
	}

	return nil
}

func (r *Runtime) pauseOtherBots(ctx context.Context, userID, currentBotID int64, message string) {
	rows, err := r.db.Query(ctx,
		`SELECT id FROM bots WHERE user_id = $1 AND id <> $2 AND status = 'running' AND deleted_at IS NULL ORDER BY id`,
		userID, currentBotID,
	)
	if err != nil {
		return
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}

	for _, id := range ids {
		other, err := r.loadBot(ctx, id)
		if err != nil || other.Status != "running" {
			continue
		}
		if err := r.pause(ctx, nil, other, pauseCauseDailyLoss, message, "bot.daily_loss_paused", "risk.daily_loss_limit", "critical"); err != nil {
			r.logger.Error("pause another bot after account daily loss failed", "bot_id", other.ID, "error_type", fmt.Sprintf("%T", err))
		}
	}
}

func (r *Runtime) pause(ctx context.Context, stats *tickStats, bot *Bot, cause pauseCause, message, activityType, riskType, severity string, metadata ...map[string]any) error {
	cause = requirePauseCause(cause)
	var eventContext map[string]any
	if len(metadata) > 0 {
		eventContext = metadata[0]
	}
	if r.commandStore != nil {
		if err := r.commandStore.Pause(ctx, PauseChange{BotID: bot.ID, Message: message, Cause: cause.String()}); err != nil {
			r.logger.Error("pause write failed", "bot_id", bot.ID, "cause", cause.String(), "error_type", fmt.Sprintf("%T", err))

			return fmt.Errorf("pause bot %d: %w", bot.ID, err)
		}
	} else if _, err := r.db.Exec(ctx,
		`UPDATE bots
		    SET status = 'paused', last_error = $2, pause_reason = $3,
		        pause_reason_recorded_at = now(), updated_at = now()
		  WHERE id = $1 AND deleted_at IS NULL`,
		bot.ID, message, cause.String(),
	); err != nil {
		r.logger.Error("pause write failed", "bot_id", bot.ID, "cause", cause.String(), "error_type", fmt.Sprintf("%T", err))

		return fmt.Errorf("pause bot %d: %w", bot.ID, err)
	}
	if stats != nil {
		stats.markPaused()
		stats.pauseCause = cause.String()
	}
	if _, err := r.cancelOpenOrders(ctx, stats, bot.UserID, bot.ID, activityType); err != nil {
		_, _ = r.db.Exec(ctx, `UPDATE bots
			SET cancel_retry_requested = true,
			    pause_reason_recorded_at = CASE WHEN status = 'paused' AND pause_reason IS NOT NULL
			                                    THEN now() ELSE pause_reason_recorded_at END,
			    updated_at = now()
			WHERE id = $1 AND deleted_at IS NULL`, bot.ID)
		r.logger.Error("pause could not cancel orders", "bot_id", bot.ID, "error_type", fmt.Sprintf("%T", err))
	}
	if activityType != "" {
		r.activity(ctx, bot.UserID, bot.ID, activityType, severity, message, eventContext)
	}
	if riskType != "" {
		r.riskEvent(ctx, bot.UserID, bot.ID, riskType, severity, message, eventContext)
	}

	return nil
}

func (r *Runtime) cancelOpenOrders(ctx context.Context, stats *tickStats, userID, botID int64, reason string) ([]openOrder, error) {
	orders, err := r.openOrders(ctx, botID)
	if err != nil {
		return nil, err
	}

	var bot *Bot
	if len(orders) > 0 {
		bot, err = r.loadBot(ctx, botID)
		if err != nil {
			return nil, err
		}
	}

	var failures []error
	for _, order := range orders {
		canceledCount := 0
		if bot != nil && bot.live() {
			canceled, err := r.cancelLiveOrder(ctx, bot, order, false)
			if err != nil {
				failures = append(failures, fmt.Errorf("cancel live order %d: %w", order.ID, err))
				r.riskEvent(ctx, userID, botID, "risk.live_cancel_failed", "critical", "A live order could not be canceled.", map[string]any{"order_id": order.ID, "client_order_id": order.ClientOrderID})
				continue
			}
			if canceled {
				canceledCount = 1
			}
		}

		tag, err := r.db.Exec(ctx,
			`UPDATE orders SET status = 'canceled', closed_at = now(), updated_at = now()
			 WHERE id = $1 AND status IN ('pending','open','partially_filled')`,
			order.ID,
		)
		if err != nil {
			failures = append(failures, fmt.Errorf("cancel order %d: %w", order.ID, err))
			r.riskEvent(ctx, userID, botID, "risk.cancel_failed", "warning", "An open order could not be canceled.", map[string]any{"order_id": order.ID})
			continue
		}
		if tag.RowsAffected() > 0 {
			canceledCount = 1
		}
		if stats != nil {
			stats.ordersCanceled += canceledCount
		}
		if order.GridLevelID != nil {
			_, _ = r.db.Exec(ctx, `UPDATE grid_levels SET state = 'canceled', updated_at = now() WHERE id = $1 AND state IN ('idle','open')`, *order.GridLevelID)
		}
	}

	_ = reason

	return orders, errors.Join(failures...)
}

func (r *Runtime) loadStrategy(ctx context.Context, bot *Bot) (strategy.State, strategy.Config, error) {
	var configuration []byte
	var rawState []byte
	var version int

	err := r.db.QueryRow(ctx,
		`SELECT configuration, state, state_version FROM strategy_configs WHERE bot_id = $1`,
		bot.ID,
	).Scan(&configuration, &rawState, &version)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return strategy.State{}, strategy.Config{}, err
	}

	return decodeStrategyConfig(bot.StrategyKey, StrategyConfig{
		Configuration: configuration,
		State:         rawState,
		StateVersion:  version,
	})
}

func decodeStrategyConfig(key string, stored StrategyConfig) (strategy.State, strategy.Config, error) {
	values := map[string]any{}
	if len(stored.Configuration) > 0 {
		decoder := json.NewDecoder(bytes.NewReader(stored.Configuration))
		decoder.UseNumber()
		if err := decoder.Decode(&values); err != nil {
			return strategy.State{}, strategy.Config{}, fmt.Errorf("decode strategy configuration: %w", err)
		}
	}

	state := strategy.NewState()
	if len(stored.State) > 0 {
		var decoded struct {
			Version int            `json:"version"`
			Data    map[string]any `json:"data"`
		}
		if err := json.Unmarshal(stored.State, &decoded); err != nil {
			return strategy.State{}, strategy.Config{}, fmt.Errorf("decode strategy state: %w", err)
		}
		if decoded.Version > 0 {
			state.Version = decoded.Version
		}
		if decoded.Data != nil {
			state.Data = decoded.Data
		}
	}
	if stored.StateVersion > 0 {
		state.Version = stored.StateVersion
	}

	return state, strategy.Config{Key: key, Values: values}, nil
}

type liveFill struct {
	ID             int64
	ExchangeFillID string
	ClientOrderID  string
	Side           string
	Price          decimal.Decimal
	// OrderPrice is the fill's level identity: the joined grid level's
	// plan-level price, falling back to the persisted order price.
	OrderPrice decimal.Decimal
	Quantity   decimal.Decimal
	Fee        decimal.Decimal
	Sequence   *int
}

// unappliedLiveFills returns exchange fills that were reconciled into
// inventory but have not yet been seen by the strategy. Paper fills are
// processed inline and are never part of this queue.
func (r *Runtime) unappliedLiveFills(ctx context.Context, botID int64) ([]liveFill, error) {
	rows, err := r.db.Query(ctx,
		`SELECT f.id, f.exchange_fill_id, COALESCE(o.client_order_id, ''), f.side,
		        f.price::text, COALESCE(gl.price, o.price)::text, f.quantity::text, COALESCE(f.fee::text, '0'), gl.sequence
		 FROM fills f
		 JOIN orders o ON o.id = f.order_id
		 LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
		 WHERE f.bot_id = $1 AND f.strategy_applied_at IS NULL AND f.exchange <> 'paper'
		 ORDER BY f.filled_at, f.id`,
		botID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var fills []liveFill
	for rows.Next() {
		var fill liveFill
		var price, orderPrice, quantity, fee string
		if err := rows.Scan(&fill.ID, &fill.ExchangeFillID, &fill.ClientOrderID, &fill.Side, &price, &orderPrice, &quantity, &fee, &fill.Sequence); err != nil {
			return nil, err
		}
		fill.Price = mustDecimal(price)
		fill.OrderPrice = mustDecimal(orderPrice)
		fill.Quantity = mustDecimal(quantity)
		fill.Fee = mustDecimal(fee)
		fills = append(fills, fill)
	}

	return fills, rows.Err()
}

// applyLiveFills feeds reconciled exchange fills through OnFill before the
// next strategy decision. The returned fill IDs are marked applied in the same
// transaction as the strategy state, so a crash cannot skip OnFill.
func (r *Runtime) applyLiveFills(ctx context.Context, bot *Bot, impl strategy.Strategy, config strategy.Config, market strategy.MarketSnapshot, state strategy.State) (strategy.State, []int64, bool, error) {
	fills, err := r.unappliedLiveFills(ctx, bot.ID)
	if err != nil {
		return state, nil, false, err
	}

	ids := make([]int64, 0, len(fills))
	stop := false

	for _, fill := range fills {
		refreshed, err := r.loadBot(ctx, bot.ID)
		if err != nil {
			return state, nil, false, err
		}
		orders, err := r.openOrders(ctx, bot.ID)
		if err != nil {
			return state, nil, false, err
		}

		clientID := fill.ClientOrderID
		decision, err := impl.OnFill(
			strategy.Input{Market: market, Bot: refreshed.snapshot(orders), Config: config, State: state},
			strategy.ExecutionFillEvent(execution.Fill{
				ClientOrderID: clientID,
				Side:          execution.Side(fill.Side),
				Price:         fill.Price,
				Quantity:      fill.Quantity,
				Fee:           fill.Fee,
				LevelSequence: fill.Sequence,
			}, fill.OrderPrice),
		)
		if err != nil {
			return state, nil, false, err
		}
		state = decision.State
		stop = stop || decision.Stop
		ids = append(ids, fill.ID)
	}

	return state, ids, stop, nil
}

func sameStrategyState(left, right strategy.State) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	return bytes.Equal(leftJSON, rightJSON)
}

func (r *Runtime) persistStrategy(ctx context.Context, botID int64, state strategy.State, appliedFillIDs []int64) error {
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode strategy state: %w", err)
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("persist strategy state: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var activeBotID int64
	if err := tx.QueryRow(ctx,
		`SELECT id FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		botID,
	).Scan(&activeBotID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("persist strategy state: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`UPDATE strategy_configs SET state = $2::jsonb, state_version = $3, updated_at = now() WHERE bot_id = $1`,
		botID, string(encoded), state.Version,
	); err != nil {
		return fmt.Errorf("persist strategy state: %w", err)
	}

	if len(appliedFillIDs) > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE fills SET strategy_applied_at = now() WHERE bot_id = $1 AND id = ANY($2::bigint[])`,
			botID, appliedFillIDs,
		); err != nil {
			return fmt.Errorf("mark live fills applied: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("persist strategy state: %w", err)
	}

	return nil
}

func (r *Runtime) syncGrid(ctx context.Context, bot *Bot, levels []strategy.GridLevelPlan, active *gridState, stats *tickStats) (*gridState, bool, error) {
	if len(levels) == 0 {
		return active, false, nil
	}

	current := execution.GridState{}
	if active != nil {
		current.Levels = make([]execution.Level, 0, len(active.Levels))
		for _, level := range active.Levels {
			current.Levels = append(current.Levels, execution.Level{Sequence: level.Sequence, Price: level.Price, Side: execution.Side(level.Side)})
		}
	}
	desired := make([]execution.Level, 0, len(levels))
	for _, level := range levels {
		desired = append(desired, execution.Level{Sequence: level.Sequence, Price: level.Price, Side: execution.Side(level.Side)})
	}
	change := execution.Reconcile(current, desired)
	if change.Empty() {
		stats.addGridMatched(len(levels))

		return active, false, nil
	}

	// Cancel live orders before taking the bot row lock. applyLiveOrder opens
	// its own transaction and locks the same bot row, so cancelling inside this
	// transaction would deadlock until the tick timeout.
	if active != nil && bot.live() {
		open, err := r.openOrders(ctx, bot.ID)
		if err != nil {
			return nil, false, err
		}
		for _, order := range open {
			canceled, err := r.cancelLiveOrder(ctx, bot, order, false)
			if err != nil {
				return nil, false, err
			}
			if canceled {
				stats.ordersCanceled++
			}
		}
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var activeBotID int64
	if err := tx.QueryRow(ctx,
		`SELECT id FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		bot.ID,
	).Scan(&activeBotID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return active, false, nil
		}
		return nil, false, err
	}

	if active != nil {
		canceled, err := tx.Exec(ctx,
			`UPDATE orders SET status = 'canceled', closed_at = now(), updated_at = now()
			 WHERE bot_id = $1 AND status IN ('pending','open','partially_filled')`,
			bot.ID,
		)
		if err != nil {
			return nil, false, err
		}
		stats.ordersCanceled += int(canceled.RowsAffected())
		if _, err := tx.Exec(ctx,
			`UPDATE grid_levels SET state = 'canceled', updated_at = now()
			 WHERE grid_id = $1 AND state IN ('idle','open')`,
			active.ID,
		); err != nil {
			return nil, false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE grids SET status = 'stopped', updated_at = now() WHERE id = $1`, active.ID); err != nil {
			return nil, false, err
		}
	}

	center := divOr(levels[0].Price.Add(levels[len(levels)-1].Price), decimal.FromInt(2))
	spacing := decimal.Zero()
	if len(levels) > 1 {
		spacing = levels[1].Price.Sub(levels[0].Price).Abs()
	}
	spacingType := string(bot.SpacingType())

	var gridID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO grids (bot_id, center_price, spacing_type, level_count, spacing_value, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 'active', now(), now()) RETURNING id`,
		bot.ID, center.String(), spacingType, len(levels), spacing.String(),
	).Scan(&gridID); err != nil {
		return nil, false, err
	}

	created := &gridState{ID: gridID, Center: center, Spacing: spacingType, SpacingVal: spacing, LevelCount: len(levels)}
	for _, level := range levels {
		var levelID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO grid_levels (grid_id, sequence, price, side, state, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 'idle', now(), now()) RETURNING id`,
			gridID, level.Sequence, level.Price.String(), string(level.Side),
		).Scan(&levelID); err != nil {
			return nil, false, err
		}
		created.Levels = append(created.Levels, GridLevel{Sequence: level.Sequence, Price: level.Price, Side: Side(level.Side), State: LevelIdle})
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}

	stats.addGridCreated(len(levels))
	if active != nil {
		stats.addGridReplaced(len(active.Levels))
	}

	return created, active != nil, nil
}

func (b *Bot) SpacingType() strategy.SpacingType {
	if b.StrategyKey == "dynamic-grid" {
		return strategy.SpacingDynamic
	}
	return strategy.SpacingArithmetic
}

func (r *Runtime) applyCancels(ctx context.Context, bot *Bot, impl strategy.Strategy, state *strategy.State, clientIDs []string, stats *tickStats) error {
	if len(clientIDs) == 0 {
		return nil
	}

	for _, clientID := range clientIDs {
		var orderID, levelID int64
		var levelSequence *int
		var exchangeOrderID, filled string
		err := r.db.QueryRow(ctx,
			`SELECT o.id, COALESCE(o.grid_level_id, 0), gl.sequence, COALESCE(o.exchange_order_id, ''), o.filled_quantity::text
			 FROM orders o LEFT JOIN grid_levels gl ON gl.id = o.grid_level_id
			 WHERE o.bot_id = $1 AND o.client_order_id = $2 AND o.status IN ('pending','open','partially_filled')`,
			bot.ID, clientID,
		).Scan(&orderID, &levelID, &levelSequence, &exchangeOrderID, &filled)
		if err != nil {
			continue
		}
		canceledCount := 0
		if bot.live() {
			liveOrder := openOrder{ID: orderID, ClientOrderID: clientID, ExchangeOrderID: exchangeOrderID, FilledQuantity: mustDecimal(filled)}
			canceled, err := r.cancelLiveOrder(ctx, bot, liveOrder, false)
			if err != nil {
				return err
			}
			if canceled {
				canceledCount = 1
			}
		}
		tag, _ := r.db.Exec(ctx, `UPDATE orders SET status = 'canceled', closed_at = now(), updated_at = now() WHERE id = $1 AND status IN ('pending','open','partially_filled')`, orderID)
		if tag.RowsAffected() > 0 {
			canceledCount = 1
		}
		if canceledCount > 0 {
			stats.ordersCanceled += canceledCount
			r.activity(ctx, bot.UserID, bot.ID, "order.canceled", "info", "Order canceled by strategy.", map[string]any{
				"client_order_id": clientID,
				"reason":          "strategy",
			})
		}
		if levelID > 0 {
			_, _ = r.db.Exec(ctx, `UPDATE grid_levels SET state = 'canceled', updated_at = now() WHERE id = $1 AND state IN ('idle','open')`, levelID)
		}
		decision, err := impl.OnCancel(r.strategyInput(ctx, bot, *state), strategy.CancelEvent{ClientOrderID: clientID, GridLevelSequence: levelSequence, Reason: "strategy"})
		if err != nil {
			return err
		}
		*state = decision.State
	}

	return nil
}

func (r *Runtime) strategyInput(ctx context.Context, bot *Bot, state strategy.State) strategy.Input {
	price := decimal.Zero()
	if raw, ok := bot.Settings["mark_price"].(string); ok {
		price = mustDecimal(raw)
	}
	orders, _ := r.openOrders(ctx, bot.ID)
	return strategy.Input{
		Market: strategy.MarketSnapshot{Price: price, RecentPrices: recentPrices(bot.Settings)},
		Bot:    bot.snapshot(orders), State: state,
	}
}

// placementPrice is the current mark price used to order intents by distance.
// A missing price leaves the strategy's order untouched.
func placementPrice(bot *Bot) decimal.Decimal {
	raw, ok := bot.Settings["mark_price"].(string)
	if !ok {
		return decimal.Zero()
	}

	return mustDecimal(raw)
}

func ordersFromSnapshot(snapshot *TickSnapshot, usable bool) []openOrder {
	if snapshot == nil || !usable {
		return nil
	}

	return snapshot.OpenOrders
}

func limitsFromSnapshot(snapshot *TickSnapshot) *RiskLimits {
	if snapshot == nil || snapshot.RiskLimits.MaxOpenOrders == 0 {
		return nil
	}

	limits := snapshot.RiskLimits

	return &limits
}

func (r *Runtime) placeOrders(ctx context.Context, bot *Bot, active *gridState, intents []strategy.OrderIntent, snapshotOpen []openOrder, snapshotLimits *RiskLimits) (int, error) {
	if active == nil {
		return 0, nil
	}

	intents = r.filterCrossedIntents(ctx, bot, intents)
	intents = strategy.SortOrderIntents(intents, placementPrice(bot))

	if bot.live() {
		return r.placeLiveOrders(ctx, bot, active, intents, snapshotOpen, snapshotLimits)
	}

	open := snapshotOpen
	var err error
	if open == nil {
		open, err = r.openOrders(ctx, bot.ID)
		if err != nil {
			return 0, err
		}
	}
	operatorCanceled := operatorDisarmedSequences(active)

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status, desired string
	var reconcilePending, cancelRetry, strategyReset bool
	if err := tx.QueryRow(ctx,
		`SELECT status, desired_status, reconcile_pending, cancel_retry_requested, strategy_reset_pending
		 FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		bot.ID,
	).Scan(&status, &desired, &reconcilePending, &cancelRetry, &strategyReset); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	if status != "running" || desired != "running" || reconcilePending || cancelRetry || strategyReset {
		return 0, nil
	}
	atPrice := map[string]bool{}
	atSequence := map[int]bool{}
	openBuyNotional := decimal.Zero()
	openBuyFee := decimal.Zero()
	reservedSell := decimal.Zero()
	for _, order := range open {
		atPrice[order.Price.String()] = true
		if order.Sequence != nil {
			atSequence[*order.Sequence] = true
		}
		remaining := order.Quantity.Sub(order.FilledQuantity)
		if order.Side == "buy" {
			notional := order.Price.Mul(remaining)
			openBuyNotional = openBuyNotional.Add(notional)
			openBuyFee = openBuyFee.Add(notional.Mul(bot.FeeRate))
		} else {
			reservedSell = reservedSell.Add(remaining)
		}
	}

	maxOpen := defaultMaxOpen
	maxNotional := mustDecimal(defaultMaxNotional)
	if snapshotLimits != nil {
		maxOpen = snapshotLimits.MaxOpenOrders
		maxNotional = snapshotLimits.MaxPositionNotional
	} else {
		maxNotionalRaw := defaultMaxNotional
		_ = tx.QueryRow(ctx,
			`SELECT COALESCE(max_open_orders, $2), COALESCE(max_position_notional::text, $4) FROM risk_limits WHERE bot_id = $1
			 UNION ALL SELECT COALESCE(max_open_orders, $2), COALESCE(max_position_notional::text, $4) FROM risk_limits WHERE user_id = $3 AND scope = 'user' AND bot_id IS NULL LIMIT 1`,
			bot.ID, defaultMaxOpen, bot.UserID, defaultMaxNotional,
		).Scan(&maxOpen, &maxNotionalRaw)
		maxNotional = mustDecimal(maxNotionalRaw)
	}

	placed := 0
	positionLimitSkips := 0
	projectedNotional := ""
	skips := &orderSkips{}
	defer func() {
		r.recordPositionLimitSkips(ctx, bot, positionLimitSkips, projectedNotional)
		r.recordInvalidOrderSkips(ctx, bot, skips)
	}()
placementLoop:
	for index, intent := range intents {
		if atPrice[intent.Price.String()] {
			continue
		}
		if intent.GridLevelSequence != nil && (atSequence[*intent.GridLevelSequence] || operatorCanceled[*intent.GridLevelSequence]) {
			continue
		}

		verdict := execution.Admit(
			execution.Candidate{Side: execution.Side(intent.Side), Price: intent.Price, Quantity: intent.Quantity},
			execution.AdmissionState{
				FreeQuote:       bot.Quote,
				BaseInventory:   bot.Base,
				OpenBuyNotional: openBuyNotional,
				OpenBuyFee:      openBuyFee,
				OpenOrderCount:  len(open) + placed,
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
		if intent.Side != strategy.SideBuy && intent.Quantity.Add(reservedSell).GreaterThan(bot.Base) {
			continue
		}
		notional := intent.Price.Mul(intent.Quantity)

		var levelID *int64
		if intent.GridLevelSequence != nil {
			var id int64
			err := tx.QueryRow(ctx, `SELECT id FROM grid_levels WHERE grid_id = $1 AND sequence = $2`, active.ID, *intent.GridLevelSequence).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				r.riskEvent(ctx, bot.UserID, bot.ID, "order.level_missing", "warning", "Grid level was missing during order placement.", map[string]any{"sequence": *intent.GridLevelSequence})
				continue
			}
			if err != nil {
				return placed, err
			}
			levelID = &id
		}

		clientID := fmt.Sprintf("go-%d-%d-%d", bot.ID, r.now().UnixNano(), index)
		var orderID int64
		err := tx.QueryRow(ctx,
			`INSERT INTO orders (bot_id, grid_id, grid_level_id, client_order_id, mode, side, type, price, quantity, filled_quantity, status, requested_at, opened_at, created_at, updated_at)
			 SELECT $1, $2, $3, $4, $5, $6, 'limit', $7, $8, 0, 'open', now(), now(), now(), now()
			 WHERE EXISTS (SELECT 1 FROM bots WHERE id = $1 AND status = 'running' AND desired_status = 'running' AND deleted_at IS NULL)
			 RETURNING id`,
			bot.ID, active.ID, levelID, clientID, bot.Mode, string(intent.Side), intent.Price.String(), intent.Quantity.String(),
		).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return placed, nil
		}
		if err != nil {
			return placed, err
		}
		if levelID != nil {
			_, _ = tx.Exec(ctx, `UPDATE grid_levels SET state = 'open', updated_at = now() WHERE id = $1`, *levelID)
		}
		atPrice[intent.Price.String()] = true
		if intent.GridLevelSequence != nil {
			atSequence[*intent.GridLevelSequence] = true
		}
		if intent.Side == strategy.SideBuy {
			openBuyNotional = openBuyNotional.Add(notional)
			openBuyFee = openBuyFee.Add(notional.Mul(bot.FeeRate))
		} else {
			reservedSell = reservedSell.Add(intent.Quantity)
		}
		placed++
	}

	if err := tx.Commit(ctx); err != nil {
		return placed, err
	}

	return placed, nil
}

// filterCrossedIntents drops any intent that is already marketable at the
// current mark. It never cancels a resting order: Match still fills those.
func (r *Runtime) filterCrossedIntents(ctx context.Context, bot *Bot, intents []strategy.OrderIntent) []strategy.OrderIntent {
	market := placementPrice(bot)
	if !market.IsPositive() || len(intents) == 0 {
		return intents
	}

	stats, _ := ctx.Value(tickStatsKey{}).(*tickStats)
	filtered := make([]strategy.OrderIntent, 0, len(intents))
	for _, intent := range intents {
		if gridguard.Crossed(string(intent.Side), intent.Price, market) {
			stats.addCrossedIntent(intent, market)
			continue
		}
		filtered = append(filtered, intent)
	}

	return filtered
}

// flushCrossedIntents writes one aggregated activity row per tick, so a stuck
// ladder cannot flood the insert-only log.
func (r *Runtime) flushCrossedIntents(ctx context.Context, stats *tickStats) {
	if stats == nil || stats.crossedIntents == 0 {
		return
	}

	r.activity(ctx, stats.userID, stats.botID, "order.crossed_level", "warning",
		fmt.Sprintf("%d order intent(s) skipped because they were already crossed by the market.", stats.crossedIntents),
		map[string]any{"orders_skipped": stats.crossedIntents, "samples": stats.crossedSamples},
	)
}

type appliedFill struct {
	ClientOrderID  string
	ExchangeFillID string
	Side           string
	Price          decimal.Decimal
	OrderPrice     decimal.Decimal
	Quantity       decimal.Decimal
	Fee            decimal.Decimal
	Sequence       *int
}

type matchedPaperFill struct {
	fill  execution.Fill
	order openOrder
}

func (r *Runtime) recordPaperFillsBatch(ctx context.Context, bot *Bot, fills []execution.Fill, byClient map[string]openOrder) ([]appliedFill, error) {
	portfolio := execution.Portfolio{
		Base:         bot.Base,
		Quote:        bot.Quote,
		AverageEntry: bot.AverageEntry,
		RealizedPnL:  bot.Realized,
		Fees:         bot.Fees,
	}

	var applied []appliedFill
	var admitted []execution.Fill
	var orders []OrderChange
	var ledger []LedgerEntry
	var levels []GridLevelChange
	var activity []ActivityEvent
	at := r.now()

	quoteCurrency, err := symbolpkg.Quote(bot.Symbol)
	if err != nil {
		return nil, err
	}

	for _, fill := range fills {
		order := byClient[fill.ClientOrderID]
		remaining := order.Quantity.Sub(order.FilledQuantity)
		running := *bot
		running.Base, running.Quote = portfolio.Base, portfolio.Quote
		if !fill.Quantity.Equals(remaining) || !fill.Quantity.IsPositive() || !paperFillAllowed(&running, fill) {
			continue
		}
		fill.FeeCurrency = quoteCurrency

		baseBefore, quoteBefore := portfolio.Base, portfolio.Quote
		if err := portfolio.Apply(fill); err != nil {
			return nil, err
		}

		admitted = append(admitted, fill)
		orders = append(orders, OrderChange{
			ClientOrderID:  fill.ClientOrderID,
			Status:         "filled",
			FilledQuantity: order.Quantity,
			ClosedAt:       &at,
		})
		ledger = append(ledger, LedgerEntry{
			FillClientOrderID: fill.ClientOrderID,
			Side:              string(fill.Side),
			Quantity:          fill.Quantity,
			Price:             fill.Price,
			BaseDelta:         portfolio.Base.Sub(baseBefore),
			QuoteDelta:        portfolio.Quote.Sub(quoteBefore),
			BaseBalance:       portfolio.Base,
			QuoteBalance:      portfolio.Quote,
			AverageEntry:      portfolio.AverageEntry,
			RealizedPnL:       portfolio.RealizedPnL,
		})
		if order.Sequence != nil {
			levels = append(levels, GridLevelChange{Sequence: *order.Sequence, State: "filled"})
		}
		activity = append(activity, ActivityEvent{
			Type:    "order.filled",
			Message: "Paper order filled.",
			Metadata: map[string]any{
				"client_order_id": fill.ClientOrderID,
				"price":           fill.Price.String(),
				"quantity":        fill.Quantity.String(),
			},
			CreatedAt: at,
		})
		applied = append(applied, appliedFill{
			ClientOrderID: fill.ClientOrderID, ExchangeFillID: fill.ClientOrderID, Side: string(fill.Side),
			Price: fill.Price, OrderPrice: order.Price, Quantity: fill.Quantity, Fee: fill.Fee, Sequence: order.Sequence,
		})
	}

	if len(applied) == 0 {
		return nil, nil
	}

	change := TickChange{
		Fills:     admitted,
		Orders:    orders,
		Inventory: &InventoryChange{Base: portfolio.Base, Quote: portfolio.Quote, AverageEntry: portfolio.AverageEntry, RealizedPnL: portfolio.RealizedPnL, Fees: portfolio.Fees},
		Ledger:    ledger,
		Activity:  activity,
	}
	if len(levels) > 0 {
		change.Grid = &GridChange{LevelStates: levels}
	}
	if err := r.tickStore.CommitTick(ctx, bot.ID, change); err != nil {
		return nil, err
	}

	bot.Base, bot.Quote, bot.AverageEntry, bot.Realized, bot.Fees =
		portfolio.Base, portfolio.Quote, portfolio.AverageEntry, portfolio.RealizedPnL, portfolio.Fees

	return applied, nil
}

func (r *Runtime) processPaperFills(ctx context.Context, bot *Bot, active *gridState, before time.Time, snapshotOpen []openOrder) ([]appliedFill, error) {
	if active == nil {
		return nil, nil
	}

	orders := snapshotOpen
	var err error
	if orders == nil {
		orders, err = r.openOrders(ctx, bot.ID)
		if err != nil {
			return nil, err
		}
	}

	quoteCurrency, err := symbolpkg.Quote(bot.Symbol)
	if err != nil {
		return nil, err
	}

	var eligible []execution.Order
	byClient := map[string]openOrder{}
	for _, order := range orders {
		if order.Status == "pending" {
			continue
		}
		if order.OpenedAt != nil && !order.OpenedAt.Before(before) {
			continue
		}
		eligible = append(eligible, execution.Order{
			ClientOrderID: order.ClientOrderID, Side: execution.Side(order.Side), Price: order.Price,
			Quantity: order.Quantity, FilledQuantity: order.FilledQuantity,
		})
		byClient[order.ClientOrderID] = order
	}

	price := mustDecimal(fmt.Sprint(bot.Settings["mark_price"]))
	fills := execution.Match(eligible, execution.PricePath{Last: price}, bot.FeeRate)
	if r.tickStore != nil {
		return r.recordPaperFillsBatch(ctx, bot, fills, byClient)
	}

	var applied []appliedFill
	for _, fill := range fills {
		order := byClient[fill.ClientOrderID]
		remaining := order.Quantity.Sub(order.FilledQuantity)
		if !fill.Quantity.Equals(remaining) || !fill.Quantity.IsPositive() {
			continue
		}
		if !paperFillAllowed(bot, fill) {
			continue
		}

		tx, err := r.db.Begin(ctx)
		if err != nil {
			return nil, err
		}
		var activeBotID int64
		if err := tx.QueryRow(ctx,
			`SELECT id FROM bots WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
			bot.ID,
		).Scan(&activeBotID); err != nil {
			_ = tx.Rollback(ctx)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, err
		}
		tag, err := tx.Exec(ctx,
			`UPDATE orders SET status = 'filled', filled_quantity = quantity, closed_at = now(), updated_at = now()
			 WHERE id = $1 AND status IN ('open','partially_filled')`,
			order.ID,
		)
		if err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			_ = tx.Rollback(ctx)
			continue
		}

		var fillID int64
		err = tx.QueryRow(ctx,
			`INSERT INTO fills (bot_id, order_id, exchange, exchange_fill_id, side, price, quantity, fee, fee_currency, filled_at, created_at, updated_at)
			 VALUES ($1, $2, 'paper', $3, $4, $5, $6, $7, $8, now(), now(), now())
			 ON CONFLICT (exchange, exchange_fill_id) DO NOTHING
			 RETURNING id`,
			bot.ID, order.ID, fill.ClientOrderID, string(fill.Side), fill.Price.String(), fill.Quantity.String(), fill.Fee.String(), quoteCurrency,
		).Scan(&fillID)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}

		newBase, newQuote, newAverage, newRealized, newFees, err := applyInventory(bot, fill)
		if err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}
		baseDelta := newBase.Sub(bot.Base)
		quoteDelta := newQuote.Sub(bot.Quote)
		if _, err := tx.Exec(ctx,
			`UPDATE bots SET base_inventory = $2, quote_inventory = $3, average_entry_price = $4,
			        realized_pnl = $5, fees_paid = $6, updated_at = now() WHERE id = $1`,
			bot.ID, newBase.String(), newQuote.String(), newAverage.String(), newRealized.String(), newFees.String(),
		); err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}

		if _, err := tx.Exec(ctx,
			`INSERT INTO inventory_ledger_entries
			 (bot_id, fill_id, side, quantity, price, base_delta, quote_delta, base_balance, quote_balance, average_entry_price, realized_pnl, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now())`,
			bot.ID, fillID, string(fill.Side), fill.Quantity.String(), fill.Price.String(),
			baseDelta.String(), quoteDelta.String(), newBase.String(), newQuote.String(), newAverage.String(), newRealized.String(),
		); err != nil {
			_ = tx.Rollback(ctx)
			return nil, err
		}

		if order.GridLevelID != nil {
			_, _ = tx.Exec(ctx, `UPDATE grid_levels SET state = 'filled', updated_at = now() WHERE id = $1`, *order.GridLevelID)
		}

		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}

		bot.Base, bot.Quote, bot.AverageEntry, bot.Realized, bot.Fees = newBase, newQuote, newAverage, newRealized, newFees
		r.activity(ctx, bot.UserID, bot.ID, "order.filled", "info", "Paper order filled.", map[string]any{
			"client_order_id": fill.ClientOrderID, "price": fill.Price.String(), "quantity": fill.Quantity.String(),
		})
		applied = append(applied, appliedFill{
			ClientOrderID: fill.ClientOrderID, ExchangeFillID: fill.ClientOrderID, Side: string(fill.Side),
			Price: fill.Price, OrderPrice: order.Price, Quantity: fill.Quantity, Fee: fill.Fee, Sequence: order.Sequence,
		})
	}

	return applied, nil
}

// paperFillAllowed preserves the fill-time inventory guards: a sell may not
// exceed the base inventory, and a buy may not exceed the quote inventory
// including its fee. These are separate from admission, which only sees the
// orders that are resting at decision time.
func paperFillAllowed(bot *Bot, fill execution.Fill) bool {
	switch fill.Side {
	case execution.SideBuy:
		return !fill.Price.Mul(fill.Quantity).Add(fill.Fee).GreaterThan(bot.Quote)
	case execution.SideSell:
		return !fill.Quantity.GreaterThan(bot.Base)
	default:
		return false
	}
}

func applyInventory(bot *Bot, fill execution.Fill) (decimal.Decimal, decimal.Decimal, decimal.Decimal, decimal.Decimal, decimal.Decimal, error) {
	portfolio := execution.Portfolio{
		Base:         bot.Base,
		Quote:        bot.Quote,
		AverageEntry: bot.AverageEntry,
		RealizedPnL:  bot.Realized,
		Fees:         bot.Fees,
	}
	if err := portfolio.Apply(fill); err != nil {
		return bot.Base, bot.Quote, bot.AverageEntry, bot.Realized, bot.Fees, err
	}

	return portfolio.Base, portfolio.Quote, portfolio.AverageEntry, portfolio.RealizedPnL, portfolio.Fees, nil
}
