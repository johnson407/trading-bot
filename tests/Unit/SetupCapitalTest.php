<?php

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Domain\Grid\SetupCapital;

it('defines decimal config values and the stablecoin key set', function () {
    $keys = array_keys(config('bot_setup.quote_capital_defaults'));
    $expected = config('money.usd_like_quotes');

    sort($keys);
    sort($expected);

    expect(config('bot_setup.viability_buffer'))->toBe('1.25')
        ->and(config('bot_setup.default_utilization'))->toBe('0.8')
        ->and($keys)->toBe($expected);
});

it('derives a quick-setup BTC floor and default for BNB/BTC', function () {
    $market = MarketData::make('BNB/BTC', '0.008', minAmount: '0.01', minNotional: '0.0001');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BNB/BTC',
        market: $market,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
    );

    expect($plan->quote)->toBe('BTC')
        ->and($plan->minimum?->toString())->toBe('0.00075')
        ->and($plan->default?->toString())->toBe('0.0009375')
        ->and($plan->utilization->toString())->toBe('0.8')
        ->and($plan->buffer->toString())->toBe('1.25');
});

it('uses a non-default preset utilization', function () {
    $market = MarketData::make('BNB/BTC', '0.008', minAmount: '0.01', minNotional: '0.0001');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BNB/BTC',
        market: $market,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.5',
    );

    expect($plan->minimum?->toString())->toBe('0.0012')
        ->and($plan->default?->toString())->toBe('0.0015')
        ->and($plan->utilization->toString())->toBe('0.5');
});

it('uses the minimum notional when it dominates an advanced order', function () {
    $market = MarketData::make('BNB/BTC', '0.008', minAmount: '0.0001', minNotional: '0.01');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BNB/BTC',
        market: $market,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
    );

    expect($plan->minimum?->toString())->toBe('0.06')
        ->and($plan->default?->toString())->toBe('0.075');
});

it('uses the configured stablecoin default when the floor is lower', function () {
    $market = MarketData::make('BTC/USDT', '50000', minAmount: '0.001', minNotional: '100');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BTC/USDT',
        market: $market,
        centerPrice: '50000',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
    );

    expect($plan->minimum?->toString())->toBe('750')
        ->and($plan->default?->toString())->toBe('1000');
});

it('raises the stablecoin default to a higher floor', function () {
    $market = MarketData::make('BTC/USDT', '50000', minAmount: '0.001', minNotional: '200');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BTC/USDT',
        market: $market,
        centerPrice: '50000',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
    );

    expect($plan->minimum?->toString())->toBe('1500')
        ->and($plan->default?->toString())->toBe('1500');
});

it('treats zero venue minimums as unavailable but keeps a stablecoin default', function () {
    $stable = app(SetupCapital::class)->plan(
        symbol: 'BTC/USDT',
        market: MarketData::make('BTC/USDT', '50000'),
        centerPrice: '50000',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
    );

    $other = app(SetupCapital::class)->plan(
        symbol: 'BNB/BTC',
        market: MarketData::make('BNB/BTC', '0.008'),
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0',
        quick: true,
        presetUtilization: '0.8',
    );

    expect($stable->minimum)->toBeNull()
        ->and($stable->default?->toString())->toBe('1000')
        ->and($other->minimum)->toBeNull()
        ->and($other->default)->toBeNull();
});

it('derives an advanced minimum from the submitted order quantity and notional', function () {
    $market = MarketData::make('BNB/BTC', '0.008', minAmount: '0.5', minNotional: '0.0001');

    $plan = app(SetupCapital::class)->plan(
        symbol: 'BNB/BTC',
        market: $market,
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
    );

    expect($plan->minimum?->toString())->toBe('0.0048')
        ->and($plan->minimum?->lessThan('0.5'))->toBeTrue()
        ->and($plan->default?->toString())->toBe('0.006');
});

it('skips the floor when market data or inputs are unavailable', function () {
    $service = app(SetupCapital::class);

    $missingMarket = $service->plan('BNB/BTC', null, '0.008', 6, '0.1', quick: false);
    $missingCenter = $service->plan('BNB/BTC', MarketData::make('BNB/BTC', '0.008', minNotional: '1'), '', 6, '0.1', quick: false);
    $missingOrder = $service->plan('BNB/BTC', MarketData::make('BNB/BTC', '0.008', minNotional: '1'), '0.008', 6, '', quick: false);

    expect($missingMarket->minimum)->toBeNull()
        ->and($missingCenter->minimum)->toBeNull()
        ->and($missingOrder->minimum)->toBeNull();
});

it('fails closed on an invalid symbol', function () {
    $plan = app(SetupCapital::class)->plan(
        symbol: 'BNB-BTC',
        market: MarketData::make('BNB/BTC', '0.008', minNotional: '1'),
        centerPrice: '0.008',
        levelsPerSide: 6,
        orderQuantity: '0.1',
        quick: false,
    );

    expect($plan->quote)->toBe('')
        ->and($plan->minimum)->toBeNull()
        ->and($plan->default)->toBeNull();
});

it('reports a minimum message with the quote asset', function () {
    $market = MarketData::make('BNB/BTC', '0.008', minAmount: '0.01', minNotional: '0.0001');

    $plan = app(SetupCapital::class)->plan('BNB/BTC', $market, '0.008', 6, '0', quick: true, presetUtilization: '0.8');

    expect($plan->isBelowMinimum('0.0001'))->toBeTrue()
        ->and($plan->isBelowMinimum('0.00075'))->toBeFalse()
        ->and($plan->minimumMessage())->toContain('0.00075 BTC');
});
