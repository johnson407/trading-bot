const DECIMAL_PATTERN = /^([+-]?)(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d+))?$/;

const DEFAULT_USD_LIKE_QUOTES = ['USD', 'USDT', 'USDC', 'BUSD', 'FDUSD', 'TUSD', 'DAI'];
const STORAGE_MAX_FRACTION_DIGITS = 16;

let moneyOptions = {
    usdLikeQuotes: new Set(DEFAULT_USD_LIKE_QUOTES),
    maxFractionDigits: STORAGE_MAX_FRACTION_DIGITS,
    defaultPriceFractionDigits: 8,
};

/**
 * Apply the values shared by the server. Called once from app.js and by tests.
 */
export function configureMoney(options = {}) {
    const quotes = Array.isArray(options.usd_like_quotes) && options.usd_like_quotes.length > 0
        ? options.usd_like_quotes
        : DEFAULT_USD_LIKE_QUOTES;

    moneyOptions = {
        usdLikeQuotes: new Set(
            quotes
                .map((quote) => String(quote).trim().toUpperCase())
                .filter((quote) => quote !== ''),
        ),
        maxFractionDigits: clampInteger(options.max_fraction_digits, STORAGE_MAX_FRACTION_DIGITS, 0, STORAGE_MAX_FRACTION_DIGITS),
        defaultPriceFractionDigits: clampInteger(options.default_price_fraction_digits, 8, 0, STORAGE_MAX_FRACTION_DIGITS),
    };
}

/**
 * Convert a decimal-ish value into a plain decimal string without exponents.
 * Invalid or non-finite values become "0".
 */
function toPlainDecimal(value) {
    if (value === null || value === undefined) {
        return '0';
    }

    if (typeof value === 'number') {
        if (!Number.isFinite(value)) {
            return '0';
        }

        value = String(value);
    }

    if (typeof value !== 'string') {
        return '0';
    }

    const match = DECIMAL_PATTERN.exec(value.trim());

    if (match === null) {
        return '0';
    }

    let [, sign, integer, fraction = '', exponent] = match;

    integer = integer === '' ? '0' : integer;

    if (exponent !== undefined) {
        const power = Number(exponent);

        if (!Number.isFinite(power) || Math.abs(power) > 1000) {
            return '0';
        }

        const digits = integer + fraction;
        const point = integer.length + power;

        if (point <= 0) {
            integer = '0';
            fraction = '0'.repeat(-point) + digits;
        } else if (point >= digits.length) {
            integer = digits + '0'.repeat(point - digits.length);
            fraction = '';
        } else {
            integer = digits.slice(0, point);
            fraction = digits.slice(point);
        }
    }

    integer = integer.replace(/^0+(?=\d)/, '') || '0';

    return `${sign}${integer}${fraction === '' ? '' : `.${fraction}`}`;
}

function clampInteger(value, fallback, minimum, maximum) {
    if (value === null || value === undefined || value === '') {
        return fallback;
    }

    const parsed = Number(value);

    if (!Number.isInteger(parsed)) {
        return fallback;
    }

    return Math.min(maximum, Math.max(minimum, parsed));
}

function splitPlain(plain) {
    const negative = plain.startsWith('-');
    const unsigned = plain.replace(/^[+-]/, '');
    const [integer, fraction = ''] = unsigned.split('.');

    return {
        negative,
        integer,
        fraction,
        nonZero: /[1-9]/.test(integer + fraction),
    };
}

function roundPlain(plain, decimals) {
    const { negative, integer, fraction } = splitPlain(plain);
    const kept = (fraction + '0'.repeat(decimals + 1)).slice(0, decimals);
    const roundingDigit = fraction.length > decimals ? fraction[decimals] : '0';

    let scaled = BigInt(integer + kept);

    if (roundingDigit >= '5') {
        scaled += 1n;
    }

    const factor = 10n ** BigInt(decimals);
    const whole = scaled / factor;
    const remainder = scaled % factor;
    const fractionText = decimals === 0
        ? ''
        : `.${remainder.toString().padStart(decimals, '0')}`;

    return {
        text: `${whole}${fractionText}`,
        scaled,
        negative,
    };
}

function trimFraction(text) {
    return text.includes('.') ? text.replace(/\.?0+$/, '') : text;
}

function adaptivePriceDecimals(unsigned, fallback) {
    const [integer, fraction = ''] = unsigned.split('.');
    const numeric = Number(`${integer}.${fraction || '0'}`);

    if (!Number.isFinite(numeric)) {
        return fallback;
    }

    if (Math.abs(numeric) >= 1000) {
        return 2;
    }

    if (Math.abs(numeric) >= 1) {
        return 4;
    }

    return 8;
}

/**
 * Format a monetary value using the quote asset's precision.
 *
 * `quote` is required; there is deliberately no USDT default.
 */
export function formatMoney(value, options = {}) {
    const quote = typeof options.quote === 'string' ? options.quote.trim().toUpperCase() : '';

    if (quote === '') {
        throw new Error('formatMoney requires a quote asset.');
    }

    const precision = options.precision;
    const precisionType = options.precisionType === 'price' ? 'price' : 'amount';
    const plain = toPlainDecimal(value);
    const parsed = splitPlain(plain);
    const usdAmount = moneyOptions.usdLikeQuotes.has(quote) && precisionType === 'amount';

    let decimals = usdAmount
        ? 2
        : clampInteger(
            precision,
            precisionType === 'price' ? adaptivePriceDecimals(plain.replace(/^-/, ''), moneyOptions.defaultPriceFractionDigits) : 8,
            0,
            moneyOptions.maxFractionDigits,
        );

    let rounded = roundPlain(plain, decimals);

    if (!usdAmount && parsed.nonZero && rounded.scaled === 0n) {
        while (decimals < moneyOptions.maxFractionDigits) {
            decimals += 1;
            rounded = roundPlain(plain, decimals);

            if (rounded.scaled !== 0n) {
                break;
            }
        }
    }

    if (parsed.nonZero && rounded.scaled === 0n) {
        const threshold = usdAmount
            ? '0.01'
            : `0.${'0'.repeat(moneyOptions.maxFractionDigits - 1)}1`;

        return parsed.negative ? `>-${threshold}` : `<${threshold}`;
    }

    const text = usdAmount ? rounded.text : trimFraction(rounded.text);
    const prefix = rounded.negative && rounded.scaled !== 0n ? '-' : '';

    return `${prefix}${text}`;
}

/**
 * Format a monetary value and prefix positive amounts with "+", for P&L.
 */
export function formatSignedMoney(value, options = {}) {
    const formatted = formatMoney(value, options);
    const zero = /^-?0(?:\.0+)?$/.test(formatted);
    const negative = formatted.startsWith('-') || formatted.startsWith('>');

    return zero || negative ? formatted : `+${formatted}`;
}

/**
 * Format a quantity by removing insignificant trailing zeroes without
 * rounding, so precision needed to distinguish values is preserved.
 */
export function formatQuantity(value) {
    const plain = toPlainDecimal(value);
    const negative = plain.startsWith('-');
    const unsigned = plain.replace(/^[+-]/, '');
    const [integer, fraction = ''] = unsigned.split('.');
    const trimmed = fraction.replace(/0+$/, '');
    const quantity = trimmed === '' ? integer : `${integer}.${trimmed}`;

    return negative && quantity !== '0' ? `-${quantity}` : quantity;
}

/**
 * Keep the original raw value when an editable field still shows the seeded
 * presentation, and otherwise submit exactly what the user entered.
 */
export function submittedMoney(formValue, displayedValue, rawValue) {
    return formValue === displayedValue ? rawValue : formValue;
}
