import assert from 'node:assert/strict';
import test from 'node:test';

import {
    configureMoney,
    formatMoney,
    formatQuantity,
    formatSignedMoney,
    submittedMoney,
} from './money.js';

configureMoney({});

test('formats fixed-scale USD-like amounts', () => {
    assert.equal(formatMoney('500.00000000', { quote: 'USDT' }), '500.00');
    assert.equal(formatMoney('1000.0000000000000000', { quote: 'USD' }), '1000.00');
});

test('renders setup capital at the quote asset precision', () => {
    assert.equal(formatMoney('0.00075', { quote: 'BTC', precision: 8 }), '0.00075');
    assert.equal(formatMoney('1000', { quote: 'USDT', precision: 8 }), '1000.00');
});

test('rounds half up to two decimals for USD-like quotes', () => {
    assert.equal(formatMoney('500.126', { quote: 'USDT' }), '500.13');
    assert.equal(formatMoney('1.005', { quote: 'USDT' }), '1.01');
    assert.equal(formatMoney('1.004', { quote: 'USDT' }), '1.00');
});

test('formats negatives and suppresses negative zero', () => {
    assert.equal(formatMoney('-25.5', { quote: 'USDT' }), '-25.50');
    assert.equal(formatMoney('-0.0000000000000000', { quote: 'USDT' }), '0.00');
});

test('formats zero and empty values', () => {
    assert.equal(formatMoney('0', { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney(0, { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney(null, { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney('', { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney(undefined, { quote: 'USDT' }), '0.00');
});

test('shows USD-like dust as a bounded value instead of zero', () => {
    assert.equal(formatMoney('0.001', { quote: 'USDT' }), '<0.01');
    assert.equal(formatMoney('-0.001', { quote: 'USDT' }), '>-0.01');
    assert.equal(formatMoney('0.0000008', { quote: 'USDC' }), '<0.01');
    assert.equal(formatMoney(1e-7, { quote: 'USDT' }), '<0.01');
});

test('formats numeric and exponent inputs without scientific notation', () => {
    assert.equal(formatMoney('1.5e2', { quote: 'USDT' }), '150.00');
    assert.equal(formatMoney('1.234e2', { quote: 'USDT' }), '123.40');
    assert.equal(formatMoney('1e99999999999999999999', { quote: 'USDT' }), '0.00');
});

test('handles whitespace, signs, grouping, and non-finite values', () => {
    assert.equal(formatMoney(' 500.00 ', { quote: 'USDT' }), '500.00');
    assert.equal(formatMoney('+25.5', { quote: 'USDT' }), '25.50');
    assert.equal(formatMoney('1234567.891', { quote: 'USDT' }), '1234567.89');
    assert.equal(formatMoney(Number.NaN, { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney(Number.POSITIVE_INFINITY, { quote: 'USDT' }), '0.00');
    assert.equal(formatMoney(Number.NEGATIVE_INFINITY, { quote: 'USDT' }), '0.00');
});

test('rounds negative half-cents away from zero', () => {
    assert.equal(formatMoney('-0.005', { quote: 'USDT' }), '-0.01');
    assert.equal(formatMoney('-0.004', { quote: 'USDT' }), '>-0.01');
});

test('formats BTC prices at market precision and trims trailing zeroes', () => {
    assert.equal(
        formatMoney('0.00796500', { quote: 'BTC', precision: 8, precisionType: 'price' }),
        '0.007965',
    );
    assert.equal(
        formatMoney('0.00796500', { quote: 'BTC', precisionType: 'price' }),
        '0.007965',
    );
    assert.equal(
        formatMoney('1234.5678', { quote: 'BTC', precisionType: 'price' }),
        '1234.57',
    );
    assert.equal(
        formatMoney('0.00000001', { quote: 'BTC', precision: 8, precisionType: 'price' }),
        '0.00000001',
    );
});

test('formats USD-like prices at the supplied precision instead of the amount rule', () => {
    assert.equal(
        formatMoney('0.00012345', { quote: 'USDT', precision: 8, precisionType: 'price' }),
        '0.00012345',
    );
    assert.equal(
        formatMoney('1234.5678', { quote: 'USDT', precision: 6, precisionType: 'price' }),
        '1234.5678',
    );
});

test('formats BTC profit and fees without collapsing to zero', () => {
    assert.equal(formatMoney('0.00004200', { quote: 'BTC' }), '0.000042');
    assert.equal(formatMoney('0.00000080', { quote: 'BTC', precision: 8 }), '0.0000008');
    assert.equal(formatMoney('0.00000001', { quote: 'BTC', precision: 8 }), '0.00000001');
    assert.equal(formatMoney('0.000000001', { quote: 'BTC', precision: 8 }), '0.000000001');
});

test('extends precision up to the 16-digit storage limit for tiny non-zero amounts', () => {
    assert.equal(
        formatMoney('0.0000000000000001', { quote: 'BTC', precision: 8 }),
        '0.0000000000000001',
    );
    assert.equal(
        formatMoney('0.00000000000000001', { quote: 'BTC', precision: 8 }),
        '<0.0000000000000001',
    );
});

test('normalizes signed zero and keeps large values in plain notation', () => {
    assert.equal(formatMoney('-0.0000000000000000', { quote: 'BTC' }), '0');
    assert.equal(formatMoney('1000000000', { quote: 'BTC' }), '1000000000');
    assert.equal(formatMoney('1e9', { quote: 'BTC' }), '1000000000');
});

test('requires an explicit quote asset', () => {
    assert.throws(() => formatMoney('1'), /quote asset/);
    assert.throws(() => formatMoney('1', { quote: '' }), /quote asset/);
    assert.throws(() => formatMoney('1', { quote: '   ' }), /quote asset/);
});

test('adds a plus sign for positive signed amounts only', () => {
    assert.equal(formatSignedMoney('25.5', { quote: 'USDT' }), '+25.50');
    assert.equal(formatSignedMoney('0', { quote: 'USDT' }), '0.00');
    assert.equal(formatSignedMoney('-25.5', { quote: 'USDT' }), '-25.50');
    assert.equal(formatSignedMoney('-0.001', { quote: 'USDT' }), '>-0.01');
    assert.equal(formatSignedMoney('0.001', { quote: 'USDT' }), '+<0.01');
});

test('trims insignificant trailing zeroes from quantities', () => {
    assert.equal(formatQuantity('0.010000000000000000'), '0.01');
    assert.equal(formatQuantity('1.0000000000000000'), '1');
    assert.equal(formatQuantity('0.00000001'), '0.00000001');
    assert.equal(formatQuantity('0.0026666666666667'), '0.0026666666666667');
});

test('formats zero, negative zero, and empty quantities', () => {
    assert.equal(formatQuantity('0.0000000000000000'), '0');
    assert.equal(formatQuantity('-0.0000000000000000'), '0');
    assert.equal(formatQuantity(''), '0');
    assert.equal(formatQuantity(null), '0');
    assert.equal(formatQuantity(undefined), '0');
});

test('keeps quantity signs and never rounds', () => {
    assert.equal(formatQuantity('-0.010000000000000000'), '-0.01');
    assert.equal(formatQuantity('+0.010000000000000000'), '0.01');
    assert.equal(formatQuantity('12.3400'), '12.34');
    assert.equal(formatQuantity('0.0000000000000000001'), '0.0000000000000000001');
});

test('normalizes numeric, exponent, whitespace, and invalid quantities', () => {
    assert.equal(formatQuantity(0.01), '0.01');
    assert.equal(formatQuantity(1e-7), '0.0000001');
    assert.equal(formatQuantity('1e-7'), '0.0000001');
    assert.equal(formatQuantity(' 0.0100 '), '0.01');
    assert.equal(formatQuantity('not-a-number'), '0');
});

test('submits the raw value only while the display is untouched', () => {
    assert.equal(submittedMoney('1000.00', '1000.00', '1000.0000000000000000'), '1000.0000000000000000');
    assert.equal(submittedMoney('1250.00', '1000.00', '1000.0000000000000000'), '1250.00');
    assert.equal(submittedMoney('', '', '2500.0000000000000000'), '2500.0000000000000000');
});
