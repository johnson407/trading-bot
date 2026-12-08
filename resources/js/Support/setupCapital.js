import { quoteAsset } from './symbol.js';

const DECIMAL_PATTERN = /^([+-]?)(\d+)(?:\.(\d+))?$/;
const SCALE = 18;
const FACTOR = 10n ** BigInt(SCALE);

function parseDecimal(value) {
    if (typeof value === 'number') {
        if (!Number.isFinite(value)) {
            return null;
        }

        value = String(value);
    }

    if (typeof value !== 'string') {
        return null;
    }

    const match = DECIMAL_PATTERN.exec(value.trim());

    if (match === null) {
        return null;
    }

    return {
        negative: match[1] === '-',
        integer: match[2],
        fraction: match[3] ?? '',
    };
}

function toScaled(value) {
    const parsed = parseDecimal(value);

    if (parsed === null) {
        return null;
    }

    const fraction = parsed.fraction.slice(0, SCALE).padEnd(SCALE, '0');
    const digits = BigInt(parsed.integer + fraction);

    return parsed.negative && digits !== 0n ? -digits : digits;
}

function fromScaled(value) {
    const negative = value < 0n;
    const digits = (negative ? -value : value).toString().padStart(SCALE + 1, '0');
    const integer = digits.slice(0, -SCALE).replace(/^0+(?=\d)/, '');
    const fraction = digits.slice(-SCALE).replace(/0+$/, '');

    return `${negative ? '-' : ''}${integer}${fraction === '' ? '' : `.${fraction}`}`;
}

function multiplyScaled(left, right) {
    return (left * right) / FACTOR;
}

function divideScaled(left, right) {
    if (right === 0n) {
        return null;
    }

    return (left * FACTOR) / right;
}

function positiveScaled(value) {
    const scaled = toScaled(value);

    return scaled !== null && scaled > 0n ? scaled : null;
}

function decimalString(value, fallback) {
    const scaled = positiveScaled(value);

    return scaled === null ? fallback : fromScaled(scaled);
}

function marketMinimum(market, key) {
    return market?.[key] ?? market?.[key.replace('_', '')] ?? '0';
}

function computeMinimum({ market, centerPrice, levelsPerSide, orderQuantity, quick, utilization }) {
    if (market === null || market === undefined) {
        return null;
    }

    const levels = Number(levelsPerSide);

    if (!Number.isInteger(levels) || levels < 1) {
        return null;
    }

    const center = positiveScaled(centerPrice);

    if (center === null) {
        return null;
    }

    const minAmount = toScaled(marketMinimum(market, 'min_amount')) ?? 0n;
    const minNotional = toScaled(marketMinimum(market, 'min_notional')) ?? 0n;

    if (quick) {
        const utilizationScaled = positiveScaled(utilization);

        if (utilizationScaled === null) {
            return null;
        }

        const perLevel = (multiplyScaled(center, minAmount) ?? 0n) > minNotional
            ? multiplyScaled(center, minAmount)
            : minNotional;

        if (perLevel <= 0n) {
            return null;
        }

        const minimum = divideScaled(perLevel * BigInt(levels), utilizationScaled);

        return minimum !== null && minimum > 0n ? fromScaled(minimum) : null;
    }

    const order = positiveScaled(orderQuantity);

    if (order === null) {
        return null;
    }

    const orderNotional = multiplyScaled(order, center) ?? 0n;
    const perLevel = orderNotional > minNotional ? orderNotional : minNotional;

    if (perLevel <= 0n) {
        return null;
    }

    return fromScaled(perLevel * BigInt(levels));
}

function computeDefault(quote, minimum, buffer, quoteDefaults) {
    const configured = quoteDefaults?.[quote] ?? quoteDefaults?.[quote?.toUpperCase?.() ?? ''];
    const configuredScaled = configured === undefined || configured === null ? null : toScaled(configured);

    if (configuredScaled !== null && configuredScaled > 0n) {
        const minimumScaled = minimum === null ? 0n : toScaled(minimum);

        return fromScaled(configuredScaled > minimumScaled ? configuredScaled : minimumScaled);
    }

    if (minimum === null) {
        return null;
    }

    const bufferScaled = positiveScaled(buffer);

    if (bufferScaled === null) {
        return null;
    }

    const amount = multiplyScaled(toScaled(minimum), bufferScaled);

    return amount !== null && amount > 0n ? fromScaled(amount) : null;
}

/**
 * Quick presets own the level count. Using the form's stale level count would
 * derive a floor from the previous preset before the preview updates it.
 */
export function capitalLevelsPerSide({ quick = true, presetLevels = null, formLevels } = {}) {
    const levels = quick ? (presetLevels ?? formLevels) : formLevels;

    return Number(levels);
}

/**
 * Mirror setupCapital.php for the browser. All monetary arithmetic stays in
 * BigInt at 18 decimal places; no float enters the calculation.
 */
export function setupCapitalPlan({
    symbol,
    market = null,
    centerPrice,
    levelsPerSide,
    orderQuantity,
    quick = true,
    presetUtilization = null,
    config = {},
} = {}) {
    const quote = quoteAsset(symbol) ?? '';
    const buffer = decimalString(config.viability_buffer, '1.25');
    const defaultUtilization = decimalString(config.default_utilization, '0.8');
    const utilization = decimalString(presetUtilization ?? defaultUtilization, defaultUtilization);

    if (quote === '') {
        return {
            quote,
            minimum: null,
            default: null,
            utilization,
            buffer,
        };
    }

    const minimum = computeMinimum({
        market,
        centerPrice,
        levelsPerSide,
        orderQuantity,
        quick,
        utilization,
    });
    const defaultAmount = computeDefault(
        quote,
        minimum,
        buffer,
        config.quote_capital_defaults ?? {},
    );

    return {
        quote,
        minimum,
        default: defaultAmount,
        utilization,
        buffer,
    };
}

function normalizeState(state = {}) {
    return {
        mode: state.mode ?? 'auto',
        quote: state.quote ?? null,
        amount: String(state.amount ?? ''),
        paper: state.paper ?? null,
        prefilled: Boolean(state.prefilled),
        autoDerived: Boolean(state.autoDerived),
    };
}

function withState(current, changes = {}) {
    return {
        mode: changes.mode ?? current.mode,
        quote: Object.prototype.hasOwnProperty.call(changes, 'quote') ? changes.quote : current.quote,
        amount: Object.prototype.hasOwnProperty.call(changes, 'amount')
            ? String(changes.amount ?? '')
            : current.amount,
        paper: Object.prototype.hasOwnProperty.call(changes, 'paper') ? changes.paper : current.paper,
        prefilled: changes.prefilled ?? current.prefilled,
        autoDerived: changes.autoDerived ?? current.autoDerived,
    };
}

/**
 * Apply one capital state transition. The form uses this for quote changes,
 * market arrivals, user input, live prefills, and paper restoration so the
 * same-quote-retain and changed-quote-clear rules live in one place.
 */
export function transitionCapital(state = {}, event = {}) {
    const current = normalizeState(state);

    if (event.type === 'quote-change') {
        if (current.mode === 'source') {
            return current;
        }

        const nextQuote = event.quote ?? null;

        // A partially typed symbol has no quote yet. Keep the current capital
        // rather than treating the transient invalid state as a quote change.
        if (nextQuote === null || nextQuote === current.quote) {
            return current;
        }

        return withState(current, {
            mode: current.mode === 'typed' ? 'required' : 'auto',
            quote: nextQuote,
            amount: '',
            prefilled: false,
            autoDerived: false,
        });
    }

    if (event.type === 'input') {
        return withState(current, {
            mode: 'typed',
            amount: event.amount,
            prefilled: false,
            autoDerived: false,
        });
    }

    if (event.type === 'market') {
        const plan = event.plan ?? null;
        const nextQuote = plan?.quote ?? current.quote;

        if (current.mode === 'source' || current.mode === 'typed') {
            return withState(current, { quote: nextQuote, autoDerived: false });
        }

        if (event.hasPrefill || current.prefilled) {
            return withState(current, { quote: nextQuote, prefilled: true, autoDerived: false });
        }

        // A market refresh alone never rewrites an existing amount. The form
        // asks for re-derivation explicitly when a default input changes
        // (preset, level count, order size, or center price), so a same-quote
        // symbol or exchange change keeps the amount as specified.
        if (current.amount !== '' && (! event.rederiveAutoDerived || ! current.autoDerived)) {
            return withState(current, { quote: nextQuote });
        }

        if (plan?.default !== null && plan?.default !== undefined) {
            return withState(current, {
                mode: 'auto',
                quote: nextQuote,
                amount: plan.default,
                prefilled: false,
                autoDerived: true,
            });
        }

        return withState(current, {
            mode: 'required',
            quote: nextQuote,
            amount: '',
            prefilled: false,
            autoDerived: false,
        });
    }

    if (event.type === 'prefill') {
        if (current.mode !== 'auto' && current.mode !== 'required') {
            return current;
        }

        if (event.prefill === null || event.prefill === undefined) {
            return withState(current, { prefilled: false, autoDerived: false });
        }

        return withState(current, {
            mode: 'auto',
            quote: event.prefill.quote ?? current.quote,
            amount: event.prefill.display ?? event.prefill.raw ?? '',
            prefilled: true,
            autoDerived: false,
        });
    }

    if (event.type === 'paper-restore') {
        const paper = event.paper ?? current.paper;
        const quote = event.quote ?? current.quote;

        if (paper !== null && paper !== undefined && paper.quote === quote) {
            return withState(current, {
                mode: paper.mode ?? 'auto',
                quote,
                amount: paper.amount ?? '',
                prefilled: false,
                autoDerived: Boolean(paper.autoDerived),
            });
        }

        return withState(current, {
            mode: 'auto',
            quote,
            amount: '',
            prefilled: false,
            autoDerived: false,
        });
    }

    if (event.type === 'source') {
        return withState(current, {
            mode: 'source',
            quote: event.quote ?? current.quote,
            amount: event.amount ?? current.amount,
            prefilled: false,
            autoDerived: false,
        });
    }

    return current;
}
