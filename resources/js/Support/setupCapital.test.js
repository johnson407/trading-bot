import assert from 'node:assert/strict';
import test from 'node:test';

import { capitalLevelsPerSide, setupCapitalPlan, transitionCapital } from './setupCapital.js';

const config = {
    quote_capital_defaults: {
        USD: 1000,
        USDT: 1000,
        USDC: 1000,
        BUSD: 1000,
        FDUSD: 1000,
        TUSD: 1000,
        DAI: 1000,
    },
    viability_buffer: '1.25',
    default_utilization: '0.8',
};

test('derives the same BNB/BTC floor and default as the PHP fixture', () => {
    const plan = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: { min_amount: '0.01', min_notional: '0.0001' },
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
        config,
    });

    assert.deepEqual(plan, {
        quote: 'BTC',
        minimum: '0.00075',
        default: '0.0009375',
        utilization: '0.8',
        buffer: '1.25',
    });
});

test('uses a non-0.8 preset utilization instead of the default', () => {
    const plan = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: { min_amount: '0.01', min_notional: '0.0001' },
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.5',
        config,
    });

    assert.equal(plan.minimum, '0.0012');
    assert.equal(plan.default, '0.0015');
    assert.equal(plan.utilization, '0.5');
});

test('keeps the configured stablecoin default when the floor is lower', () => {
    const plan = setupCapitalPlan({
        symbol: 'BTC/USDT',
        market: { min_amount: '0.001', min_notional: '100' },
        centerPrice: '50000',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
        config,
    });

    assert.equal(plan.minimum, '750');
    assert.equal(plan.default, '1000');
});

test('treats zero venue minimums as unavailable but keeps a stablecoin default', () => {
    const stable = setupCapitalPlan({
        symbol: 'BTC/USDT',
        market: { min_amount: '0', min_notional: '0' },
        centerPrice: '50000',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
        config,
    });
    const other = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: { min_amount: '0', min_notional: '0' },
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
        config,
    });

    assert.equal(stable.minimum, null);
    assert.equal(stable.default, '1000');
    assert.equal(other.minimum, null);
    assert.equal(other.default, null);
});

test('derives an advanced floor from the submitted order quantity', () => {
    const plan = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: { min_amount: '0.5', min_notional: '0.0001' },
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
        config,
    });

    assert.equal(plan.minimum, '0.0048');
    assert.equal(plan.default, '0.006');
});

test('skips the floor without market data or a positive center', () => {
    const missingMarket = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: null,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
        config,
    });
    const missingCenter = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: { min_amount: '0', min_notional: '1' },
        centerPrice: '',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
        config,
    });

    assert.equal(missingMarket.minimum, null);
    assert.equal(missingCenter.minimum, null);
});

test('leaves capital empty when no market default can be derived', () => {
    const plan = setupCapitalPlan({
        symbol: 'BNB/BTC',
        market: null,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '',
        quick: false,
        config,
    });
    const next = transitionCapital(state({ quote: 'BTC', amount: '' }), {
        type: 'market',
        plan,
    });

    assert.equal(plan.minimum, null);
    assert.equal(plan.default, null);
    assert.equal(next.mode, 'required');
    assert.equal(next.amount, '');
});

test('fails closed on an invalid symbol', () => {
    const plan = setupCapitalPlan({
        symbol: 'BNB-BTC',
        market: { min_amount: '0', min_notional: '1' },
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
        config,
    });

    assert.equal(plan.quote, '');
    assert.equal(plan.minimum, null);
    assert.equal(plan.default, null);
});

function state(overrides = {}) {
    return {
        mode: 'auto',
        quote: 'USDT',
        amount: '1000',
        paper: null,
        prefilled: false,
        autoDerived: false,
        ...overrides,
    };
}

test('quick presets use the preset level count for the capital floor', () => {
    assert.equal(capitalLevelsPerSide({ quick: true, presetLevels: 10, formLevels: 6 }), 10);
    assert.equal(capitalLevelsPerSide({ quick: false, presetLevels: 10, formLevels: 6 }), 6);
    assert.equal(capitalLevelsPerSide({ quick: true, presetLevels: null, formLevels: 6 }), 6);
});

test('keeps amount and mode when the quote is unchanged', () => {
    const next = transitionCapital(state(), { type: 'quote-change', quote: 'USDT' });

    assert.deepEqual(next, state());
});

test('clears untouched capital and stays auto when the quote changes', () => {
    const next = transitionCapital(state(), { type: 'quote-change', quote: 'BTC' });

    assert.equal(next.mode, 'auto');
    assert.equal(next.quote, 'BTC');
    assert.equal(next.amount, '');
});

test('clears typed capital and requires a new amount when the quote changes', () => {
    const next = transitionCapital(state({ mode: 'typed' }), { type: 'quote-change', quote: 'BTC' });

    assert.equal(next.mode, 'required');
    assert.equal(next.quote, 'BTC');
    assert.equal(next.amount, '');
});

test('applies the policy default to an empty auto field', () => {
    const next = transitionCapital(state({ amount: '' }), {
        type: 'market',
        plan: { quote: 'BTC', minimum: '0.00075', default: '0.0009375' },
    });

    assert.equal(next.mode, 'auto');
    assert.equal(next.quote, 'BTC');
    assert.equal(next.amount, '0.0009375');
});

test('keeps a retained amount and shows the new floor', () => {
    const next = transitionCapital(state(), {
        type: 'market',
        plan: { quote: 'USDT', minimum: '1500', default: '1500' },
    });

    assert.equal(next.mode, 'auto');
    assert.equal(next.amount, '1000');
});

test('keeps an auto-derived amount on a same-quote market refresh', () => {
    const next = transitionCapital(state({ amount: '1000', autoDerived: true }), {
        type: 'market',
        plan: { quote: 'USDT', minimum: '1500', default: '1500' },
    });

    assert.equal(next.mode, 'auto');
    assert.equal(next.amount, '1000');
    assert.equal(next.autoDerived, true);
});

test('re-derives an auto-derived amount when a default input changes', () => {
    const next = transitionCapital(state({ amount: '1000', autoDerived: true }), {
        type: 'market',
        plan: { quote: 'USDT', minimum: '1500', default: '1500' },
        rederiveAutoDerived: true,
    });

    assert.equal(next.mode, 'auto');
    assert.equal(next.amount, '1500');
    assert.equal(next.autoDerived, true);
});

test('never re-derives a user-retained amount when a default input changes', () => {
    const next = transitionCapital(state({ amount: '1000', autoDerived: false }), {
        type: 'market',
        plan: { quote: 'USDT', minimum: '1500', default: '1500' },
        rederiveAutoDerived: true,
    });

    assert.equal(next.mode, 'auto');
    assert.equal(next.amount, '1000');
    assert.equal(next.autoDerived, false);
});

test('keeps typed capital when a partially typed symbol has no quote', () => {
    const next = transitionCapital(state({ mode: 'typed', amount: '1200' }), {
        type: 'quote-change',
        quote: null,
    });

    assert.equal(next.mode, 'typed');
    assert.equal(next.amount, '1200');
    assert.equal(next.quote, 'USDT');
});

test('never rewrites a typed amount when the market arrives', () => {
    const next = transitionCapital(state({ mode: 'typed', amount: '1200' }), {
        type: 'market',
        plan: { quote: 'USDT', minimum: '1500', default: '1500' },
    });

    assert.equal(next.mode, 'typed');
    assert.equal(next.amount, '1200');
});

test('requires input when no default can be derived', () => {
    const next = transitionCapital(state({ amount: '' }), {
        type: 'market',
        plan: { quote: 'BTC', minimum: null, default: null },
    });

    assert.equal(next.mode, 'required');
    assert.equal(next.amount, '');
});

test('marks user input as typed', () => {
    const next = transitionCapital(state({ mode: 'required', amount: '' }), {
        type: 'input',
        amount: '0.001',
    });

    assert.equal(next.mode, 'typed');
    assert.equal(next.amount, '0.001');
});

test('applies a live prefill only to auto or required capital', () => {
    const auto = transitionCapital(state({ amount: '' }), {
        type: 'prefill',
        prefill: { quote: 'USDT', display: '980.00', raw: '980' },
    });
    const typed = transitionCapital(state({ mode: 'typed', amount: '1200' }), {
        type: 'prefill',
        prefill: { quote: 'USDT', display: '980.00', raw: '980' },
    });

    assert.equal(auto.mode, 'auto');
    assert.equal(auto.amount, '980.00');
    assert.equal(auto.prefilled, true);
    assert.equal(typed.mode, 'typed');
    assert.equal(typed.amount, '1200');
});

test('restores paper capital only when the quote matches', () => {
    const restored = transitionCapital(state({ mode: 'auto' }), {
        type: 'paper-restore',
        quote: 'USDT',
        paper: { quote: 'USDT', amount: '1000', mode: 'typed' },
    });
    const mismatched = transitionCapital(state({ mode: 'auto' }), {
        type: 'paper-restore',
        quote: 'BTC',
        paper: { quote: 'USDT', amount: '1000', mode: 'typed' },
    });

    assert.equal(restored.mode, 'typed');
    assert.equal(restored.amount, '1000');
    assert.equal(mismatched.mode, 'auto');
    assert.equal(mismatched.amount, '');
});

test('source-backed capital is fixed', () => {
    const next = transitionCapital(
        state({ mode: 'source', quote: 'USDT', amount: '2500' }),
        { type: 'quote-change', quote: 'BTC' },
    );

    assert.equal(next.mode, 'source');
    assert.equal(next.quote, 'USDT');
    assert.equal(next.amount, '2500');
});
