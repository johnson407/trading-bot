const SYMBOL_PATTERN = /^([A-Z0-9]{2,12})\/([A-Z0-9]{2,12})$/;

/**
 * Normalize a BASE/QUOTE symbol by trimming surrounding whitespace and
 * uppercasing it. Returns null when the value is not a valid pair.
 */
export function normalizeSymbol(symbol) {
    if (typeof symbol !== 'string') {
        return null;
    }

    const normalized = symbol.trim().toUpperCase();
    const match = SYMBOL_PATTERN.exec(normalized);

    if (match === null || match[1] === match[2]) {
        return null;
    }

    return `${match[1]}/${match[2]}`;
}

export function isValidSymbol(symbol) {
    return normalizeSymbol(symbol) !== null;
}

export function baseAsset(symbol) {
    const normalized = normalizeSymbol(symbol);

    return normalized === null ? null : normalized.split('/')[0];
}

export function quoteAsset(symbol) {
    const normalized = normalizeSymbol(symbol);

    return normalized === null ? null : normalized.split('/')[1];
}

/**
 * Convert a canonical symbol to a venue representation. Binance uses the
 * uppercase no-separator form; MAX uses the lowercase no-separator form.
 */
export function venueSymbol(symbol, venue = 'binance') {
    const normalized = normalizeSymbol(symbol);

    if (normalized === null) {
        return null;
    }

    const compact = normalized.replace('/', '');

    return venue === 'max' ? compact.toLowerCase() : compact.toUpperCase();
}
