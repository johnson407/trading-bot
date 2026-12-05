import { formatMoney } from './money.js';

export function planLevels(plan, { quote, pricePrecision = null, amountPrecision = null } = {}) {
    return (plan?.levels ?? []).map((level) => ({
        key: `${level.side}-${level.sequence}`,
        sequence: level.sequence,
        side: level.side,
        price: formatMoney(level.price, {
            quote,
            precision: pricePrecision,
            precisionType: 'price',
        }),
        quantity: level.quantity,
        notional: formatMoney(level.notional, {
            quote,
            precision: amountPrecision,
        }),
    }));
}

/**
 * Raw fallbacks used when the quote asset is not known yet. They keep the
 * preview readable without asking formatMoney for a missing quote.
 */
export function rawPlanLevels(plan) {
    return (plan?.levels ?? []).map((level) => ({
        key: `${level.side}-${level.sequence}`,
        sequence: level.sequence,
        side: level.side,
        price: String(level.price ?? '—'),
        quantity: level.quantity,
        notional: String(level.notional ?? '—'),
    }));
}

export function planSummary(plan, { quote, amountPrecision = null } = {}) {
    return {
        orderCount: plan?.order_count ?? 0,
        levelsPerSide: plan?.levels_per_side ?? 0,
        buyNotional: formatMoney(plan?.buy_notional ?? '0', {
            quote,
            precision: amountPrecision,
        }),
        sellNotional: formatMoney(plan?.sell_notional ?? '0', {
            quote,
            precision: amountPrecision,
        }),
    };
}

export function rawPlanSummary(plan) {
    return {
        orderCount: plan?.order_count ?? 0,
        levelsPerSide: plan?.levels_per_side ?? 0,
        buyNotional: String(plan?.buy_notional ?? '—'),
        sellNotional: String(plan?.sell_notional ?? '—'),
    };
}

export function limitUsage(plan, limits, { quote, amountPrecision = null } = {}) {
    return {
        orders: `${plan?.order_count ?? 0} of ${limits?.max_open_orders ?? 0}`,
        position: `${formatMoney(plan?.buy_notional ?? '0', {
            quote,
            precision: amountPrecision,
        })} of ${formatMoney(limits?.max_position_notional ?? '0', {
            quote,
            precision: amountPrecision,
        })}`,
    };
}

export function rawLimitUsage(plan, limits) {
    return {
        orders: `${plan?.order_count ?? 0} of ${limits?.max_open_orders ?? 0}`,
        position: `${String(plan?.buy_notional ?? '—')} of ${String(limits?.max_position_notional ?? '—')}`,
    };
}

export function warningItems(warnings) {
    return (warnings ?? []).map((warning) => ({
        code: warning.code,
        message: warning.message,
    }));
}

export function warningMessages(warnings) {
    return warningItems(warnings).map((warning) => warning.message);
}

export function errorMessages(errors) {
    return (errors ?? []).map((error) => error.message);
}
