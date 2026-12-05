import assert from 'node:assert/strict';
import test from 'node:test';

import {
    baseAsset,
    isValidSymbol,
    normalizeSymbol,
    quoteAsset,
    venueSymbol,
} from './symbol.js';

test('normalizes whitespace and casing into a canonical pair', () => {
    assert.equal(normalizeSymbol(' bnb/btc '), 'BNB/BTC');
    assert.equal(normalizeSymbol('eth/usdt'), 'ETH/USDT');
    assert.equal(normalizeSymbol('BNB/BTC'), 'BNB/BTC');
});

test('derives base and quote assets without inventing a quote', () => {
    assert.equal(baseAsset('BNB/BTC'), 'BNB');
    assert.equal(quoteAsset('BNB/BTC'), 'BTC');
    assert.equal(quoteAsset('ETH/USDT'), 'USDT');
    assert.equal(quoteAsset('BNB'), null);
    assert.equal(baseAsset('BNB'), null);
});

test('rejects malformed, identical, and unsupported symbols', () => {
    const invalid = [
        '',
        'BNB',
        'BNB/',
        '/BTC',
        'BNB/BTC/USDT',
        'BTC/BTC',
        'BNB-BTC',
        'B/BTC',
        'BNB/B',
        'BNBBBBBBBBBBBB/BTC',
        'BNB /BTC',
        'BNB/ BTC',
    ];

    for (const symbol of invalid) {
        assert.equal(normalizeSymbol(symbol), null, symbol);
        assert.equal(isValidSymbol(symbol), false, symbol);
        assert.equal(quoteAsset(symbol), null, symbol);
    }
});

test('converts to explicit venue representations', () => {
    assert.equal(venueSymbol('BNB/BTC', 'binance'), 'BNBBTC');
    assert.equal(venueSymbol('BNB/BTC', 'max'), 'bnbbtc');
    assert.equal(venueSymbol('bnb/btc'), 'BNBBTC');
    assert.equal(venueSymbol('BNB', 'binance'), null);
});
