const DECIMAL_PATTERN = /^([+-]?)(\d+)(?:\.(\d+))?$/;
const DECIMAL_SCALE = 18;
const DECIMAL_FACTOR = 10n ** BigInt(DECIMAL_SCALE);
const DEFAULT_UTILIZATION = '0.8';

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

    const fraction = parsed.fraction.slice(0, DECIMAL_SCALE).padEnd(DECIMAL_SCALE, '0');
    const digits = BigInt(parsed.integer + fraction);

    return parsed.negative && digits !== 0n ? -digits : digits;
}

function fromScaled(value) {
    const negative = value < 0n;
    const digits = (negative ? -value : value).toString().padStart(DECIMAL_SCALE + 1, '0');
    const integer = digits.slice(0, -DECIMAL_SCALE).replace(/^0+(?=\d)/, '');
    const fraction = digits.slice(-DECIMAL_SCALE).replace(/0+$/, '');

    return `${negative ? '-' : ''}${integer}${fraction === '' ? '' : `.${fraction}`}`;
}

function isPositive(value) {
    const scaled = toScaled(value);

    return scaled !== null && scaled > 0n;
}

function divideScaled(left, right) {
    if (right === 0n) {
        return null;
    }

    return (left * DECIMAL_FACTOR) / right;
}

function scaleValue(value, ratio) {
    const scaled = toScaled(value);

    if (scaled === null || scaled <= 0n || ratio === null) {
        return '';
    }

    return fromScaled((scaled * ratio) / DECIMAL_FACTOR);
}

function truncateToPrecision(value, precision) {
    const scaled = toScaled(value);

    if (scaled === null) {
        return '';
    }

    // A missing precision means the venue did not report one; keep the full
    // value instead of truncating to zero decimals.
    if (precision === null || precision === undefined) {
        return fromScaled(scaled);
    }

    const digits = Number(precision);

    if (!Number.isInteger(digits) || digits < 0 || digits >= DECIMAL_SCALE) {
        return fromScaled(scaled);
    }

    const quantum = 10n ** BigInt(DECIMAL_SCALE - digits);

    return fromScaled((scaled / quantum) * quantum);
}

function deriveOrderQuantity({
    capital,
    levels,
    center,
    amountPrecision,
    utilization = DEFAULT_UTILIZATION,
}) {
    const capitalScaled = toScaled(capital);
    const centerScaled = toScaled(center);
    const utilizationScaled = toScaled(utilization);
    const levelCount = Number(levels);

    if (capitalScaled === null || capitalScaled <= 0n
        || centerScaled === null || centerScaled <= 0n
        || utilizationScaled === null || utilizationScaled <= 0n
        || !Number.isInteger(levelCount) || levelCount < 1) {
        return '';
    }

    const allocated = (capitalScaled * utilizationScaled) / DECIMAL_FACTOR;

    if (allocated <= 0n) {
        return '';
    }

    const quantity = divideScaled(allocated / BigInt(levelCount), centerScaled);

    if (quantity === null || quantity <= 0n) {
        return '';
    }

    return truncateToPrecision(fromScaled(quantity), amountPrecision);
}

function clampDistance(value, precision, field, problems, precisionLabel = 'price') {
    if (!isPositive(value)) {
        return value ?? '';
    }

    const truncated = truncateToPrecision(value, precision);

    if (!isPositive(truncated)) {
        problems.push({
            field,
            message: `${field.replaceAll('_', ' ')} is too small for the symbol's ${precision}-decimal ${precisionLabel} precision.`,
        });

        return '';
    }

    return truncated;
}

/**
 * Re-anchor price-dependent setup values when the user changes the symbol.
 *
 * Arithmetic spacing and absolute distances scale by the new-to-old center
 * ratio, geometric spacing fractions stay unchanged, and the order size is
 * re-derived from capital, level count, and the new center. A missing market
 * price clears the stale price-dependent values instead of inventing one.
 */
export function reanchorForSymbol({
    previousSymbol,
    nextSymbol,
    form,
    market,
    spacingType = form?.spacing_type ?? 'arithmetic',
    utilization = DEFAULT_UTILIZATION,
    force = false,
    centerOnly = false,
} = {}) {
    const current = { ...form };
    const problems = [];

    if (!force && previousSymbol === nextSymbol) {
        return { values: current, problems };
    }

    const last = market?.last;
    const center = isPositive(last) ? String(last).trim() : '';
    const previousCenter = isPositive(current.center_price) ? toScaled(current.center_price) : null;
    const nextCenter = isPositive(center) ? toScaled(center) : null;
    const ratio = previousCenter !== null && nextCenter !== null
        ? (nextCenter * DECIMAL_FACTOR) / previousCenter
        : null;
    const amountPrecision = market?.amount_precision ?? null;
    const pricePrecision = market?.price_precision ?? null;

    current.center_price = center;

    if (center === '') {
        current.order_quantity = '';
        current.trailing_distance = '';
        current.min_spacing = '';
        current.max_spacing = '';
        current.initial_spacing = '';
        current.max_order_quantity = '';

        if (spacingType !== 'geometric') {
            current.spacing_value = '';
        }

        return { values: current, problems };
    }

    // "Use current price" replaces only the center. The symbol did not change,
    // so the user's spacing model and order size must stay untouched.
    if (centerOnly) {
        return { values: current, problems };
    }

    if (spacingType === 'geometric') {
        current.spacing_value = current.spacing_value ?? '';
    } else {
        current.spacing_value = clampDistance(
            scaleValue(current.spacing_value, ratio),
            pricePrecision,
            'spacing_value',
            problems,
        );
    }

    current.trailing_distance = clampDistance(
        scaleValue(current.trailing_distance, ratio),
        pricePrecision,
        'trailing_distance',
        problems,
    );
    current.min_spacing = clampDistance(
        scaleValue(current.min_spacing, ratio),
        pricePrecision,
        'min_spacing',
        problems,
    );
    current.max_spacing = clampDistance(
        scaleValue(current.max_spacing, ratio),
        pricePrecision,
        'max_spacing',
        problems,
    );
    current.initial_spacing = clampDistance(
        scaleValue(current.initial_spacing, ratio),
        pricePrecision,
        'initial_spacing',
        problems,
    );

    const orderQuantity = deriveOrderQuantity({
        capital: current.capital_allocation,
        levels: current.level_count,
        center,
        amountPrecision,
        utilization,
    });

    current.order_quantity = orderQuantity;

    const previousOrder = isPositive(form?.order_quantity) ? toScaled(form.order_quantity) : null;
    const nextOrder = isPositive(orderQuantity) ? toScaled(orderQuantity) : null;
    const previousMax = isPositive(form?.max_order_quantity) ? toScaled(form.max_order_quantity) : null;

    if (nextOrder === null) {
        current.max_order_quantity = '';
    } else if (previousOrder !== null && previousMax !== null) {
        current.max_order_quantity = clampDistance(
            fromScaled((previousMax * nextOrder) / previousOrder),
            amountPrecision,
            'max_order_quantity',
            problems,
            'amount',
        );
    } else {
        current.max_order_quantity = clampDistance(
            orderQuantity,
            amountPrecision,
            'max_order_quantity',
            problems,
            'amount',
        );
    }

    return { values: current, problems };
}

/**
 * Merge values derived by the preview endpoint into the form. User-entered
 * fields such as name and capital are left untouched, and the existing values
 * survive a switch from quick setup to advanced mode.
 */
export function mergeDerivedValues(form, values) {
    if (!values) {
        return { ...form };
    }

    return {
        ...form,
        strategy_key: values.strategy_key ?? form.strategy_key,
        level_count: Number(values.level_count ?? form.level_count),
        spacing_type: values.spacing_type ?? form.spacing_type,
        spacing_value: values.spacing_value ?? form.spacing_value,
        order_quantity: values.order_quantity ?? form.order_quantity,
        trailing_distance: values.trailing_distance ?? form.trailing_distance,
    };
}

export function previewPayload({ setupMode, form, presetKey }) {
    if (form.source_backtest_run_id) {
        return { source_backtest_run_id: form.source_backtest_run_id };
    }

    const base = {
        exchange: form.exchange,
        symbol: form.symbol,
        capital_allocation: String(form.capital_allocation ?? ''),
        center_price: String(form.center_price ?? ''),
    };

    if (setupMode === 'quick') {
        return {
            preset_key: presetKey,
            ...base,
        };
    }

    return {
        ...base,
        strategy_key: form.strategy_key,
        level_count: Number(form.level_count),
        spacing_type: form.spacing_type,
        spacing_value: String(form.spacing_value ?? ''),
        order_quantity: String(form.order_quantity ?? ''),
        trailing_distance: form.trailing_distance,
        size_multiplier: form.size_multiplier,
        max_order_quantity: form.max_order_quantity,
        max_increases: form.max_increases,
        min_spacing: form.min_spacing,
        max_spacing: form.max_spacing,
        initial_spacing: form.initial_spacing,
        volatility_multiplier: form.volatility_multiplier,
        recalculation_interval_seconds: form.recalculation_interval_seconds,
        spacing_hysteresis_percent: form.spacing_hysteresis_percent,
    };
}

/**
 * True while the form's price-dependent geometry still belongs to a previous
 * symbol. Preview and save must wait until market anchoring completes for the
 * current symbol, otherwise a slow or failed fetch can submit stale values.
 */
export function marketAnchoringPending({ loading = false, anchoredSymbol = null, symbol } = {}) {
    return loading === true || anchoredSymbol !== symbol;
}

export function hiddenFields(strategyKey) {
    return strategyKey === 'dynamic-grid' ? ['spacing_type', 'spacing_value'] : [];
}

export function marketNotice(available) {
    return available
        ? null
        : 'Current market price is unavailable. Enter a center price manually.';
}
