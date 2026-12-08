import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

import {
    hiddenFields,
    marketAnchoringPending,
    marketNotice,
    mergeDerivedValues,
    previewPayload,
    reanchorForSymbol,
} from './botSetup.js';

function reanchorValues(options) {
    return reanchorForSymbol(options).values;
}

const derived = {
    strategy_key: 'simple-grid',
    level_count: 6,
    spacing_type: 'geometric',
    spacing_value: '0.004',
    order_quantity: '0.0026666666666667',
};

test('applying preset values keeps the user-entered fields intact', () => {
    const form = {
        name: 'My bot',
        capital_allocation: '1000',
        center_price: '50000',
        level_count: 1,
        spacing_type: 'arithmetic',
        spacing_value: '1',
        order_quantity: '1',
    };

    const next = mergeDerivedValues(form, derived);

    assert.equal(next.name, 'My bot');
    assert.equal(next.capital_allocation, '1000');
    assert.equal(next.center_price, '50000');
    assert.equal(next.strategy_key, 'simple-grid');
    assert.equal(next.level_count, 6);
    assert.equal(next.spacing_type, 'geometric');
    assert.equal(next.spacing_value, '0.004');
    assert.equal(next.order_quantity, '0.0026666666666667');
});

test('switching to advanced mode keeps the derived values', () => {
    const form = mergeDerivedValues({ name: 'My bot' }, derived);
    const payload = previewPayload({ setupMode: 'advanced', form, presetKey: 'balanced' });

    assert.equal(payload.strategy_key, 'simple-grid');
    assert.equal(payload.level_count, 6);
    assert.equal(payload.spacing_type, 'geometric');
    assert.equal(payload.spacing_value, '0.004');
    assert.equal(payload.order_quantity, '0.0026666666666667');
    assert.equal('preset_key' in payload, false);
});

test('quick setup preview sends the preset key and lets the server derive values', () => {
    const payload = previewPayload({
        setupMode: 'quick',
        form: {
            exchange: 'binance',
            symbol: 'BTC/USDT',
            capital_allocation: '1000',
            center_price: '50000',
        },
        presetKey: 'balanced',
    });

    assert.deepEqual(payload, {
        preset_key: 'balanced',
        exchange: 'binance',
        symbol: 'BTC/USDT',
        capital_allocation: '1000',
        center_price: '50000',
    });
});

test('advanced preview includes dynamic-grid hysteresis', () => {
    const payload = previewPayload({
        setupMode: 'advanced',
        form: {
            strategy_key: 'dynamic-grid',
            level_count: 6,
            order_quantity: '1',
            min_spacing: '50',
            max_spacing: '500',
            spacing_hysteresis_percent: '20',
        },
    });

    assert.equal(payload.spacing_hysteresis_percent, '20');
});

test('dynamic grids hide the shared spacing fields', () => {
    assert.deepEqual(hiddenFields('dynamic-grid'), ['spacing_type', 'spacing_value']);
    assert.deepEqual(hiddenFields('simple-grid'), []);
});

test('market data failure keeps a manual center price usable', () => {
    assert.equal(marketNotice(true), null);
    assert.match(marketNotice(false), /unavailable/i);

    const payload = previewPayload({
        setupMode: 'quick',
        form: { exchange: 'binance', symbol: 'BTC/USDT', capital_allocation: '1000', center_price: '50000' },
        presetKey: 'balanced',
    });

    assert.equal(payload.center_price, '50000');
});

function arithmeticForm(overrides = {}) {
    return {
        symbol: 'BTC/USDT',
        capital_allocation: '0.048',
        center_price: '50000',
        level_count: 6,
        spacing_type: 'arithmetic',
        spacing_value: '100',
        order_quantity: '0.001',
        trailing_distance: '200',
        min_spacing: '50',
        max_spacing: '500',
        initial_spacing: '75',
        max_order_quantity: '0.01',
        ...overrides,
    };
}

test('reanchoring an arithmetic grid scales absolute prices and distances', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm(),
        market: { last: '0.008', price_precision: 6, amount_precision: 8 },
        spacingType: 'arithmetic',
    });

    assert.equal(next.symbol, 'BTC/USDT');
    assert.equal(next.center_price, '0.008');
    assert.equal(next.spacing_value, '0.000016');
    assert.equal(next.trailing_distance, '0.000032');
    assert.equal(next.min_spacing, '0.000008');
    assert.equal(next.max_spacing, '0.00008');
    assert.equal(next.initial_spacing, '0.000012');
    assert.equal(next.order_quantity, '0.8');
    assert.equal(next.max_order_quantity, '8');
});

test('reanchoring a geometric grid keeps the spacing fraction', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({ spacing_type: 'geometric', spacing_value: '0.004' }),
        market: { last: '0.008', price_precision: 6, amount_precision: 8 },
        spacingType: 'geometric',
    });

    assert.equal(next.center_price, '0.008');
    assert.equal(next.spacing_value, '0.004');
    assert.equal(next.trailing_distance, '0.000032');
    assert.equal(next.order_quantity, '0.8');
});

test('reanchoring derives order quantity at the market amount precision', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BTC/USDT',
        force: true,
        form: arithmeticForm({
            capital_allocation: '1000',
            center_price: '49000',
            order_quantity: '0.001',
        }),
        market: { last: '50000', price_precision: 2, amount_precision: 8 },
        spacingType: 'arithmetic',
    });

    assert.equal(next.order_quantity, '0.00266666');
    assert.equal(next.center_price, '50000');
});

test('reanchoring without a reported amount precision keeps the derived quantity untruncated', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({ capital_allocation: '1', level_count: 8 }),
        market: { last: '3', price_precision: 2 },
        spacingType: 'arithmetic',
    });

    assert.equal(next.order_quantity, '0.033333333333333333');
});

test('using the current price replaces only the center and keeps the spacing model', () => {
    const form = arithmeticForm({
        capital_allocation: '1000',
        center_price: '49000',
        order_quantity: '0.001',
        spacing_value: '100',
        trailing_distance: '200',
        min_spacing: '50',
        max_spacing: '500',
        initial_spacing: '75',
        max_order_quantity: '0.01',
    });

    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BTC/USDT',
        force: true,
        centerOnly: true,
        form,
        market: { last: '50000', price_precision: 2, amount_precision: 8 },
        spacingType: 'arithmetic',
    });

    assert.equal(next.center_price, '50000');
    assert.equal(next.spacing_value, '100');
    assert.equal(next.trailing_distance, '200');
    assert.equal(next.min_spacing, '50');
    assert.equal(next.max_spacing, '500');
    assert.equal(next.initial_spacing, '75');
    assert.equal(next.order_quantity, '0.001');
    assert.equal(next.max_order_quantity, '0.01');
});

test('reanchoring clears dependent fields when market data is missing', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm(),
        market: null,
        spacingType: 'arithmetic',
    });

    assert.equal(next.center_price, '');
    assert.equal(next.spacing_value, '');
    assert.equal(next.order_quantity, '');
    assert.equal(next.trailing_distance, '');
    assert.equal(next.min_spacing, '');
    assert.equal(next.max_spacing, '');
    assert.equal(next.initial_spacing, '');
    assert.equal(next.max_order_quantity, '');

    const geometric = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({ spacing_type: 'geometric', spacing_value: '0.004' }),
        market: null,
        spacingType: 'geometric',
    });

    assert.equal(geometric.spacing_value, '0.004');
    assert.equal(geometric.center_price, '');
});

test('reanchoring a dynamic grid scales or clears initial spacing', () => {
    const scaled = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({ strategy_key: 'dynamic-grid', initial_spacing: '75' }),
        market: { last: '0.008', price_precision: 6, amount_precision: 8 },
    });

    assert.equal(scaled.initial_spacing, '0.000012');

    const cleared = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({ strategy_key: 'dynamic-grid', initial_spacing: '75' }),
        market: null,
    });

    assert.equal(cleared.initial_spacing, '');
});

test('treats the form as pending until market anchoring catches up with the symbol', () => {
    assert.equal(marketAnchoringPending({ loading: false, anchoredSymbol: 'BTC/USDT', symbol: 'BTC/USDT' }), false);
    assert.equal(marketAnchoringPending({ loading: true, anchoredSymbol: 'BTC/USDT', symbol: 'BTC/USDT' }), true);
    assert.equal(marketAnchoringPending({ loading: false, anchoredSymbol: 'BTC/USDT', symbol: 'BNB/BTC' }), true);
    assert.equal(marketAnchoringPending({ loading: false, anchoredSymbol: null, symbol: 'BTC/USDT' }), true);
    assert.equal(marketAnchoringPending({ loading: false, anchoredSymbol: 'BNB/BTC', symbol: 'BNB/BTC' }), false);
});

test('reanchoring leaves the form unchanged when the symbol is unchanged', () => {
    const form = arithmeticForm();

    assert.deepEqual(reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BTC/USDT',
        form,
        market: { last: '60000', amount_precision: 8 },
        spacingType: 'arithmetic',
    }), form);
});

test('a symbol change without editing the center sends the new market values to preview', () => {
    const form = arithmeticForm();
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form,
        market: { last: '0.008', price_precision: 6, amount_precision: 8 },
        spacingType: 'arithmetic',
    });
    const payload = previewPayload({ setupMode: 'advanced', form: { ...next, symbol: 'BNB/BTC' }, presetKey: 'balanced' });

    assert.equal(payload.symbol, 'BNB/BTC');
    assert.equal(payload.center_price, '0.008');
    assert.notEqual(payload.center_price, '50000');
    assert.equal(payload.order_quantity, '0.8');
});

test('reanchoring uses the selected preset utilization for order size', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm({
            capital_allocation: '0.048',
            center_price: '50000',
            order_quantity: '0.001',
        }),
        market: { last: '0.008', price_precision: 6, amount_precision: 8 },
        spacingType: 'arithmetic',
        utilization: '0.5',
    });

    assert.equal(next.order_quantity, '0.5');
});

test('reanchoring truncates scaled distances to the symbol price precision', () => {
    const next = reanchorValues({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm(),
        market: { last: '0.008', price_precision: 5, amount_precision: 8 },
        spacingType: 'arithmetic',
    });

    assert.equal(next.spacing_value, '0.00001');
    assert.equal(next.trailing_distance, '0.00003');
});

test('reanchoring reports distances that truncate to zero', () => {
    const result = reanchorForSymbol({
        previousSymbol: 'BTC/USDT',
        nextSymbol: 'BNB/BTC',
        form: arithmeticForm(),
        market: { last: '0.008', price_precision: 2, amount_precision: 8 },
        spacingType: 'arithmetic',
    });

    assert.equal(result.values.spacing_value, '');
    assert.ok(result.problems.some((problem) => problem.field === 'spacing_value'));
    assert.ok(result.problems.some((problem) => problem.field === 'min_spacing'));
});

test('create page keeps the live confirmation strings', () => {
    const source = readFileSync(new URL('../Pages/Bots/Create.vue', import.meta.url), 'utf8');

    assert.match(source, /live_confirmation: ''/);
    assert.ok(source.includes('form.errors.live_confirmation'));
    assert.ok(source.includes('${form.name} on ${form.exchange}'));
    assert.ok(source.includes('expectedConfirmation'));
});

test('create page blocks preview and save while a symbol change is pending', () => {
    const source = readFileSync(new URL('../Pages/Bots/Create.vue', import.meta.url), 'utf8');

    assert.ok(source.includes('marketAnchoringPending'));
    assert.ok(source.includes('const marketPending = computed'));
    assert.ok(source.includes('resetPreview();'));
    assert.ok(source.includes("if (!priceReady.value || marketPending.value || hasSetupProblems.value)"));
    assert.ok(source.includes('requestSymbol !== form.symbol'));
    assert.ok(source.includes(':disabled="form.processing || !priceReady || marketPending || hasSetupProblems"'));
});
