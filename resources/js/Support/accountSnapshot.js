import { formatMoney } from './money.js';
import { isValidSymbol, quoteAsset } from './symbol.js';

const DECIMAL_PATTERN = /^([+-]?)(\d+)(?:\.(\d+))?$/;
const SCALE = 18n;
const FACTOR = 10n ** SCALE;
const HUNDRED_SCALED = 100n * FACTOR;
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

    const fraction = parsed.fraction.slice(0, Number(SCALE)).padEnd(Number(SCALE), '0');
    const digits = BigInt(parsed.integer + fraction);

    return parsed.negative && digits !== 0n ? -digits : digits;
}

function fromScaled(value) {
    const negative = value < 0n;
    const digits = (negative ? -value : value).toString().padStart(Number(SCALE) + 1, '0');
    const integer = digits.slice(0, -Number(SCALE)).replace(/^0+(?=\d)/, '');
    const fraction = digits.slice(-Number(SCALE)).replace(/0+$/, '');

    return `${negative ? '-' : ''}${integer}${fraction === '' ? '' : `.${fraction}`}`;
}

export function isPositiveDecimal(value) {
    const scaled = toScaled(value);

    return scaled !== null && scaled > 0n;
}

export { quoteAsset };

/**
 * Apply max(0, free_quote * (1 - reserve_percent / 100) - reserve_min_quote).
 * Returns the exact raw decimal string, or null when the balance is missing,
 * non-positive, or entirely consumed by the reserve.
 */
export function computeReserveCapital(freeQuote, reservePercent = '2', reserveMinQuote = '0') {
    const free = toScaled(freeQuote);

    if (free === null || free <= 0n) {
        return null;
    }

    let percent = toScaled(reservePercent);

    if (percent === null || percent < 0n) {
        percent = 0n;
    }

    if (percent >= HUNDRED_SCALED) {
        return null;
    }

    const minimum = toScaled(reserveMinQuote);

    if (minimum === null || minimum < 0n) {
        return null;
    }

    const afterReserve = (free * (HUNDRED_SCALED - percent)) / HUNDRED_SCALED;
    const capital = afterReserve - minimum;

    return capital <= 0n ? null : fromScaled(capital);
}

export function findBalance(result, asset) {
    const balances = result?.snapshot?.balances;

    if (!result?.available || result?.snapshot?.balances_available === false || !Array.isArray(balances)) {
        return null;
    }

    return balances.find((balance) => balance?.asset === asset) ?? null;
}

export function snapshotMatchesCredential(result, credentialId) {
    return result?.snapshot?.credential_id === credentialId;
}

/**
 * Resolve the live-only capital prefill for the selected symbol's quote asset.
 */
export function liveCapitalPrefill({ result, symbol, reservePercent = '2', reserveMinQuote = '0', amountPrecision = null } = {}) {
    const quote = quoteAsset(symbol);

    if (quote === null) {
        return null;
    }

    const balance = findBalance(result, quote);
    const raw = balance === null ? null : computeReserveCapital(balance.free, reservePercent, reserveMinQuote);

    if (raw === null) {
        return null;
    }

    return {
        quote,
        raw,
        display: formatMoney(raw, { quote, precision: amountPrecision }),
    };
}

export function shouldApplyPrefill({ mode, sourceMode, capitalTouched }) {
    return mode === 'live' && !sourceMode && !capitalTouched;
}

export function restorePaperCapital({ capital, capitalTouched, prefill, paperCapital }) {
    if (prefill !== null && !capitalTouched && capital === prefill.display) {
        return paperCapital;
    }

    return capital;
}

/**
 * Drop a prefill that belongs to a different quote asset. When the visible
 * capital still shows that old prefill, clear it so a USDT amount is never
 * submitted as BTC capital (or vice versa).
 */
export function reconcilePrefill({ prefill, symbol, capital, capitalTouched = false }) {
    const quote = quoteAsset(symbol);

    if (prefill === null || prefill === undefined) {
        return { prefill: null, capital };
    }

    if (quote !== null && prefill.quote === quote) {
        return { prefill, capital };
    }

    return {
        prefill: null,
        capital: !capitalTouched && capital === prefill.display ? '' : capital,
    };
}

export function symbolOptions(result, { sourceMode = false } = {}) {
    if (sourceMode || !result?.available || !result?.snapshot) {
        return [];
    }

    const symbols = result.snapshot.markets
        .map((market) => market?.symbol)
        .filter((symbol) => typeof symbol === 'string' && isValidSymbol(symbol));

    return [...new Set(symbols)].sort();
}

export function snapshotState(result) {
    if (result === null || result === undefined) {
        return 'cold';
    }

    if (!result.available) {
        return 'unavailable';
    }

    return result.stale ? 'stale' : 'fresh';
}

export function capturedAtLabel(value) {
    if (typeof value !== 'string') {
        return '';
    }

    const match = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2})/.exec(value);

    return match === null ? value : `${match[1]} ${match[2]} UTC`;
}

export function balanceContext(result, mode = 'paper') {
    const testnet = Boolean(result?.snapshot?.testnet);

    return {
        scope: 'Whole-account balance, shared by every bot that uses this credential.',
        liveLimit: 'Only one active live bot may use this credential at a time.',
        funds: testnet ? 'Sandbox funds (testnet), not production money.' : 'Production funds.',
        paper:
            mode === 'paper'
                ? 'Reference only: paper capital and P&L do not use exchange balances.'
                : '',
    };
}

export function unavailableMessage(result, loading = false) {
    if (loading) {
        return 'Loading the account snapshot...';
    }

    if (result === null || result === undefined) {
        return 'No cached account snapshot yet. Enter the symbol and capital manually.';
    }

    if (result.reason === 'authentication') {
        return "The exchange rejected this credential's read permission. Check that reading is enabled and that the key belongs to the selected exchange.";
    }

    if (result.reason === 'cooldown') {
        const retry = Number(result.retry_after_seconds);

        return Number.isFinite(retry) && retry > 0
            ? `The account snapshot is cooling down. Try again in ${retry} seconds.`
            : 'The account snapshot is cooling down. Try again shortly.';
    }

    if (result.reason === 'unavailable') {
        return 'The exchange account snapshot is unavailable right now. Enter the symbol and capital manually.';
    }

    return 'The account snapshot is unavailable. Enter the symbol and capital manually.';
}
