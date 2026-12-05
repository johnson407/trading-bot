import assert from 'node:assert/strict';
import test from 'node:test';

import {
    balanceContext,
    capturedAtLabel,
    computeReserveCapital,
    liveCapitalPrefill,
    quoteAsset,
    reconcilePrefill,
    restorePaperCapital,
    shouldApplyPrefill,
    snapshotMatchesCredential,
    snapshotState,
    symbolOptions,
    unavailableMessage,
} from './accountSnapshot.js';
import { submittedMoney } from './money.js';

function snapshotResult({ balancesAvailable = true, testnet = false } = {}) {
    return {
        available: true,
        stale: false,
        retry_after_seconds: null,
        reason: null,
        snapshot: {
            credential_id: 3,
            exchange: 'binance',
            testnet,
            captured_at: '2026-11-29T12:34:56+00:00',
            markets: [
                { symbol: 'BTC/USDT', base: 'BTC', quote: 'USDT', active: true, min_amount: null, min_notional: null },
                { symbol: 'ETH/BTC', base: 'ETH', quote: 'BTC', active: true, min_amount: null, min_notional: null },
            ],
            balances: balancesAvailable
                ? [
                      { asset: 'BTC', free: '2', used: '0', total: '2' },
                      { asset: 'USDT', free: '1000', used: '0', total: '1000' },
                  ]
                : [],
            balances_available: balancesAvailable,
            truncated: false,
        },
    };
}

test('applies the reserve formula to the selected quote balance', () => {
    const prefill = liveCapitalPrefill({
        result: snapshotResult(),
        symbol: 'ETH/USDT',
        reservePercent: '2',
        reserveMinQuote: '0',
    });

    assert.deepEqual(prefill, { quote: 'USDT', raw: '980', display: '980.00' });
    assert.equal(submittedMoney('980.00', '980.00', prefill.raw), '980');
    assert.equal(submittedMoney('975.00', '980.00', prefill.raw), '975.00');
});

test('uses the quote asset of the selected symbol', () => {
    assert.equal(quoteAsset('ETH/BTC'), 'BTC');
    assert.equal(quoteAsset('BTC/USDT'), 'USDT');
    assert.equal(quoteAsset('BTCUSDT'), null);

    const prefill = liveCapitalPrefill({
        result: snapshotResult(),
        symbol: 'ETH/BTC',
        reservePercent: '2',
        reserveMinQuote: '0',
    });

    assert.equal(prefill.quote, 'BTC');
    assert.equal(prefill.display, '1.96');
});

test('formats a small BTC prefill at the quote amount precision', () => {
    const result = snapshotResult();
    result.snapshot.balances[0].free = '0.05';

    const prefill = liveCapitalPrefill({
        result,
        symbol: 'ETH/BTC',
        amountPrecision: 8,
    });

    assert.equal(prefill.quote, 'BTC');
    assert.equal(prefill.raw, '0.049');
    assert.equal(prefill.display, '0.049');
});

test('keeps the exact BTC prefill amount when the display is untouched', () => {
    const result = snapshotResult();
    result.snapshot.balances[0].free = '0.00502347';

    const prefill = liveCapitalPrefill({
        result,
        symbol: 'ETH/BTC',
        amountPrecision: 6,
    });

    assert.equal(prefill.display, '0.004923');
    assert.equal(submittedMoney(prefill.display, prefill.display, prefill.raw), prefill.raw);
});

test('subtracts the absolute reserve floor and refuses exhausted balances', () => {
    const result = snapshotResult();
    result.snapshot.balances[1].free = '100';

    assert.equal(
        computeReserveCapital('1000', '2', '10'),
        '970',
    );
    assert.equal(computeReserveCapital('100', '2', '98'), null);
    assert.equal(computeReserveCapital('100', '2', '99'), null);
    assert.equal(computeReserveCapital('100', '90', '20'), null);
    assert.equal(computeReserveCapital('0', '2', '0'), null);
    assert.equal(computeReserveCapital('0.5', '100', '0'), null);
});

test('returns no prefill for a missing quote balance or unavailable balances', () => {
    assert.equal(
        liveCapitalPrefill({ result: snapshotResult(), symbol: 'DOGE/EUR', reservePercent: '2' }),
        null,
    );
    assert.equal(
        liveCapitalPrefill({ result: snapshotResult({ balancesAvailable: false }), symbol: 'ETH/USDT' }),
        null,
    );
    assert.equal(liveCapitalPrefill({ result: null, symbol: 'ETH/USDT' }), null);
});

test('only applies the prefill in live mode and never to source runs', () => {
    assert.equal(shouldApplyPrefill({ mode: 'paper', sourceMode: false, capitalTouched: false }), false);
    assert.equal(shouldApplyPrefill({ mode: 'live', sourceMode: false, capitalTouched: false }), true);
    assert.equal(shouldApplyPrefill({ mode: 'live', sourceMode: false, capitalTouched: true }), false);
    assert.equal(shouldApplyPrefill({ mode: 'live', sourceMode: true, capitalTouched: false }), false);
});

test('restores paper capital on live to paper only while untouched', () => {
    const prefill = { display: '980.00', raw: '980' };

    assert.equal(
        restorePaperCapital({ capital: '980.00', capitalTouched: false, prefill, paperCapital: '1000' }),
        '1000',
    );
    assert.equal(
        restorePaperCapital({ capital: '1200.00', capitalTouched: true, prefill, paperCapital: '1000' }),
        '1200.00',
    );
    assert.equal(
        restorePaperCapital({ capital: '975.00', capitalTouched: false, prefill, paperCapital: '1000' }),
        '975.00',
    );
    assert.equal(
        restorePaperCapital({ capital: '980.00', capitalTouched: false, prefill: null, paperCapital: '1000' }),
        '980.00',
    );
});

test('drops a prefill that belongs to the previous quote asset', () => {
    const usdtPrefill = { quote: 'USDT', raw: '980', display: '980.00' };

    assert.deepEqual(
        reconcilePrefill({
            prefill: usdtPrefill,
            symbol: 'ETH/BTC',
            capital: '980.00',
        }),
        { prefill: null, capital: '' },
    );

    assert.deepEqual(
        reconcilePrefill({
            prefill: usdtPrefill,
            symbol: 'ETH/BTC',
            capital: '1200.00',
        }),
        { prefill: null, capital: '1200.00' },
    );

    assert.deepEqual(
        reconcilePrefill({
            prefill: usdtPrefill,
            symbol: 'ETH/USDT',
            capital: '980.00',
        }),
        { prefill: usdtPrefill, capital: '980.00' },
    );
});

test('offers snapshot symbols only when usable and not source-locked', () => {
    assert.deepEqual(symbolOptions(snapshotResult()), ['BTC/USDT', 'ETH/BTC']);
    assert.deepEqual(symbolOptions(snapshotResult(), { sourceMode: true }), []);
    assert.deepEqual(symbolOptions({ available: false, snapshot: null }), []);
    assert.deepEqual(symbolOptions(null), []);
});

test('matches a snapshot to the credential it was captured for', () => {
    assert.equal(snapshotMatchesCredential(snapshotResult(), 3), true);
    assert.equal(snapshotMatchesCredential(snapshotResult(), 4), false);
    assert.equal(snapshotMatchesCredential({ snapshot: null }, 3), false);
    assert.equal(snapshotMatchesCredential({ snapshot: { credential_id: null } }, 3), false);
    assert.equal(snapshotMatchesCredential(null, 3), false);
    assert.equal(snapshotMatchesCredential(undefined, 3), false);
});

test('labels whole-account balances, sandbox funds, and shared wallet context', () => {
    const testnet = balanceContext(snapshotResult({ testnet: true }), 'paper');
    const production = balanceContext(snapshotResult({ testnet: false }), 'live');

    assert.match(testnet.scope, /Whole-account balance/);
    assert.match(testnet.liveLimit, /Only one active live bot/);
    assert.match(testnet.funds, /Sandbox funds \(testnet\)/);
    assert.match(testnet.paper, /Reference only/);
    assert.match(production.funds, /Production funds/);
    assert.equal(production.paper, '');
});

test('classifies snapshot freshness and capture time', () => {
    assert.equal(snapshotState(null), 'cold');
    assert.equal(snapshotState({ available: false }), 'unavailable');
    assert.equal(snapshotState({ available: true, stale: true }), 'stale');
    assert.equal(snapshotState({ available: true, stale: false }), 'fresh');
    assert.equal(capturedAtLabel('2026-11-29T12:34:56+00:00'), '2026-11-29 12:34 UTC');
    assert.equal(capturedAtLabel(null), '');
});

test('explains unavailable states without raw exchange details', () => {
    assert.match(unavailableMessage(null), /No cached account snapshot/);
    assert.match(unavailableMessage({ reason: 'authentication' }), /read permission/);
    assert.match(unavailableMessage({ reason: 'cooldown', retry_after_seconds: 7 }), /7 seconds/);
    assert.match(unavailableMessage({ reason: 'unavailable' }), /unavailable right now/);
    assert.doesNotMatch(unavailableMessage({ reason: 'authentication' }), /raw exchange body/);
});
