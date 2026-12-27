package runtime

import (
	"context"
	"fmt"
	"reflect"
	"sort"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
	"github.com/johnson407/trading-bot/engine/internal/exchange"
	"github.com/johnson407/trading-bot/engine/internal/strategy"
)

// normalizeLiveDisarmState rewrites legacy venue-rounded disarm prices to the
// active grid's plan-level prices before fills, pruning, or strategy
// evaluation. If rules or levels are unavailable it leaves the state unchanged
// and lets the rest of the tick proceed.
func (r *Runtime) normalizeLiveDisarmState(ctx context.Context, bot *Bot, state strategy.State, active *gridState) strategy.State {
	if bot == nil || !bot.live() || active == nil || len(active.Levels) == 0 {
		return state
	}
	entries, ok := state.Get("disarmed_levels", nil).(map[string]any)
	if !ok || len(entries) == 0 {
		return state
	}
	if !needsDisarmNormalization(entries, active.Levels) {
		return state
	}

	client, err := r.liveClient(ctx, bot)
	if err != nil {
		r.warnDisarmNormalization(bot.ID, "live client unavailable", err)
		return state
	}
	rules, err := client.Rules(ctx, bot.Symbol)
	if err != nil {
		r.warnDisarmNormalization(bot.ID, "symbol rules unavailable", err)
		return state
	}

	normalized, _ := normalizeDisarmedLevels(state, active.Levels, rules)

	return normalized
}

func (r *Runtime) warnDisarmNormalization(botID int64, reason string, err error) {
	if r.logger == nil {
		return
	}
	r.logger.Warn("live disarm normalization skipped; "+reason, "bot_id", botID, "error_type", fmt.Sprintf("%T", err))
}

func needsDisarmNormalization(entries map[string]any, levels []GridLevel) bool {
	planPrices := planPriceSet(levels)
	for key, raw := range entries {
		if _, ok := raw.(map[string]any); !ok {
			continue
		}
		if valueNeedsNormalization(key, planPrices) {
			return true
		}
		if entry, ok := raw.(map[string]any); ok {
			if pair, ok := entry["pair"].(string); ok && pair != "" && valueNeedsNormalization(pair, planPrices) {
				return true
			}
		}
	}

	return false
}

func valueNeedsNormalization(value string, planPrices map[string]struct{}) bool {
	if _, canonical := planPrices[value]; canonical {
		return false
	}
	if _, err := decimal.Of(value); err != nil {
		return false
	}

	return true
}

func planPriceSet(levels []GridLevel) map[string]struct{} {
	prices := make(map[string]struct{}, len(levels))
	for _, level := range levels {
		prices[level.Price.String()] = struct{}{}
	}

	return prices
}

// normalizeDisarmedLevels maps legacy venue-rounded keys and paired prices to
// plan-level prices. An ambiguous key disarms every matching plan level; an
// ambiguous pair is cleared so neither paired fills nor pruning can re-arm the
// entry. Unmatched or malformed entries are left unchanged. Existing canonical
// entries keep their metadata when a legacy entry also maps to that level.
func normalizeDisarmedLevels(state strategy.State, levels []GridLevel, rules exchange.Rules) (strategy.State, bool) {
	raw, ok := state.Get("disarmed_levels", nil).(map[string]any)
	if !ok || len(raw) == 0 || len(levels) == 0 {
		return state, false
	}

	planPrices := planPriceSet(levels)
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	normalized := make(map[string]any, len(raw))
	// Preserve entries that already use canonical plan-price keys before any
	// legacy expansion can claim their slots.
	for _, key := range keys {
		if _, canonical := planPrices[key]; !canonical {
			continue
		}
		if entry, ok := raw[key].(map[string]any); ok {
			normalized[key] = copyMap(entry)
		} else {
			normalized[key] = raw[key]
		}
	}

	for _, key := range keys {
		rawEntry := raw[key]
		entry, ok := rawEntry.(map[string]any)
		if !ok {
			if _, exists := normalized[key]; !exists {
				normalized[key] = rawEntry
			}
			continue
		}

		entry = copyMap(entry)
		if pair, present := entry["pair"].(string); present && pair != "" {
			if canonical, matched := normalizeDisarmPair(pair, levels, rules); matched {
				entry["pair"] = canonical
			}
		}

		_, canonicalKey := planPrices[key]
		if canonicalKey {
			normalized[key] = entry
		}

		candidates, matched := normalizeDisarmKey(key, levels, rules)
		if !matched {
			if _, exists := normalized[key]; !exists {
				normalized[key] = entry
			}
			continue
		}
		for _, candidate := range candidates {
			if _, exists := normalized[candidate]; !exists {
				normalized[candidate] = entry
			}
		}
	}

	if reflect.DeepEqual(raw, normalized) {
		return state, false
	}

	return state.Merge(map[string]any{"disarmed_levels": normalized}), true
}

// normalizeDisarmKey returns every canonical plan price matching a stored key,
// either exactly or by venue rounding. Returning all matches keeps colliding
// levels disarmed and stays idempotent once entries use canonical keys.
func normalizeDisarmKey(value string, levels []GridLevel, rules exchange.Rules) ([]string, bool) {
	parsed, err := decimal.Of(value)
	if err != nil {
		return nil, false
	}

	candidates := planPriceMatches(parsed, levels, rules)
	if len(candidates) == 0 {
		return nil, false
	}

	return candidates, true
}

// normalizeDisarmPair returns the canonical pair or an empty pair when more
// than one plan level matches the stored value.
func normalizeDisarmPair(value string, levels []GridLevel, rules exchange.Rules) (string, bool) {
	parsed, err := decimal.Of(value)
	if err != nil {
		return value, false
	}

	candidates := planPriceMatches(parsed, levels, rules)
	switch len(candidates) {
	case 0:
		return value, false
	case 1:
		return candidates[0], true
	default:
		return "", true
	}
}

func planPriceMatches(parsed decimal.Decimal, levels []GridLevel, rules exchange.Rules) []string {
	candidates := make([]string, 0, len(levels))
	for _, level := range levels {
		price := level.Price.String()
		exact := level.Price.Equals(parsed)
		rounded, ok := roundOrderValue(level.Price, rules.PriceStep, rules.PricePrecision)
		if (!exact && (!ok || !rounded.Equals(parsed))) || hasCandidate(candidates, price) {
			continue
		}
		candidates = append(candidates, price)
	}
	sort.Strings(candidates)

	return candidates
}

func hasCandidate(candidates []string, price string) bool {
	for _, existing := range candidates {
		if existing == price {
			return true
		}
	}

	return false
}

func copyMap(source map[string]any) map[string]any {
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}

	return copied
}
