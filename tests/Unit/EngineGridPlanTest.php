<?php

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Domain\Grid\Enums\GridPlanProblemSeverity;
use App\Domain\Grid\ValueObjects\GridPlan;
use App\Domain\Grid\ValueObjects\GridPlanProblem;
use App\Domain\Grid\ValueObjects\GridPlanRequest;
use App\Domain\Support\Decimal;
use App\Services\Engine\GridPlanClient;

function evaluateGridPlan(array $overrides = [], array $request = []): GridPlan
{
    return app(GridPlanClient::class)->evaluate(new GridPlanRequest(
        strategyKey: $request['strategyKey'] ?? 'simple-grid',
        configuration: array_replace(gridPlanConfiguration(), $overrides),
        symbol: $request['symbol'] ?? 'BTC/USDT',
        capitalAllocation: $request['capitalAllocation'] ?? '1000',
        marketPrice: $request['marketPrice'] ?? null,
        limits: $request['limits'] ?? null,
        market: $request['market'] ?? null,
    ));
}

function gridPlanConfiguration(): array
{
    return [
        'center_price' => '50000',
        'levels_per_side' => 3,
        'spacing_type' => 'arithmetic',
        'spacing_value' => '100',
        'order_quantity' => '0.001',
    ];
}

it('appends a problem without changing the evaluated plan', function () {
    $plan = evaluateGridPlan();
    $problem = new GridPlanProblem(
        code: 'plan.minimum_capital',
        field: 'capital_allocation',
        message: 'Capital allocation is below the minimum viable capital.',
    );

    $withProblem = $plan->withProblem($problem);

    expect($withProblem->problems)->toHaveCount(count($plan->problems) + 1)
        ->and($withProblem->errors())->toHaveCount(1)
        ->and($withProblem->errors()[0]->code)->toBe('plan.minimum_capital')
        ->and($withProblem->errors()[0]->field)->toBe('capital_allocation')
        ->and($withProblem->levels)->toBe($plan->levels)
        ->and($withProblem->centerPrice->toString())->toBe($plan->centerPrice->toString())
        ->and($withProblem->orderQuantity->toString())->toBe($plan->orderQuantity->toString())
        ->and($withProblem->buyNotional->toString())->toBe($plan->buyNotional->toString())
        ->and($withProblem->sellNotional->toString())->toBe($plan->sellNotional->toString())
        ->and($withProblem->orderCount)->toBe($plan->orderCount);
});

it('evaluates an arithmetic ladder with per-level sizes and totals', function () {
    $plan = evaluateGridPlan();

    expect($plan->isValid())->toBeTrue()
        ->and($plan->errors())->toBe([])
        ->and(array_map(fn ($level) => $level->price->toString(), $plan->levels))
        ->toBe(['49700', '49800', '49900', '50100', '50200', '50300'])
        ->and(array_map(fn ($level) => $level->side->value, $plan->levels))
        ->toBe(['buy', 'buy', 'buy', 'sell', 'sell', 'sell'])
        ->and(array_map(fn ($level) => $level->quantity->toString(), $plan->levels))
        ->toBe(['0.001', '0.001', '0.001', '0.001', '0.001', '0.001'])
        ->and(array_map(fn ($level) => $level->notional->toString(), $plan->levels))
        ->toBe(['49.7', '49.8', '49.9', '50.1', '50.2', '50.3'])
        ->and($plan->orderCount)->toBe(6)
        ->and($plan->buyNotional->toString())->toBe('149.4')
        ->and($plan->sellNotional->toString())->toBe('150.6');
});

it('evaluates a geometric ladder', function () {
    $plan = evaluateGridPlan([
        'center_price' => '100',
        'levels_per_side' => 2,
        'spacing_type' => 'geometric',
        'spacing_value' => '0.1',
        'order_quantity' => '1',
    ]);

    expect($plan->isValid())->toBeTrue()
        ->and(array_map(fn ($level) => $level->price->toString(), $plan->levels))
        ->toBe(['82.6446280991735537', '90.9090909090909091', '110', '121'])
        ->and(array_map(fn ($level) => $level->side->value, $plan->levels))
        ->toBe(['buy', 'buy', 'sell', 'sell']);
});

it('reports a hard stop for geometric spacing of one or more', function () {
    $plan = evaluateGridPlan([
        'spacing_type' => 'geometric',
        'spacing_value' => '1',
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors())->toHaveCount(1)
        ->and($plan->errors()[0]->severity)->toBe(GridPlanProblemSeverity::Error)
        ->and($plan->errors()[0]->field)->toBe('spacing_value')
        ->and($plan->errors()[0]->code)->toBe('plan.invalid_configuration');
});

it('reports a hard stop for a non-positive level price', function () {
    $plan = evaluateGridPlan([
        'center_price' => '100',
        'spacing_value' => '100',
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors()[0]->field)->toBe('spacing_value')
        ->and($plan->errors()[0]->message)->toContain('positive level price');
});

it('reports a hard stop for duplicate level prices', function () {
    $plan = evaluateGridPlan([
        'spacing_value' => '0.000000000000000001',
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors()[0]->field)->toBe('spacing_value')
        ->and($plan->errors()[0]->message)->toContain('duplicate');
});

it('rejects duplicate levels after market price rounding', function () {
    $plan = evaluateGridPlan([
        'center_price' => '0.008',
        'levels_per_side' => 2,
        'spacing_value' => '0.0001',
    ], [
        'symbol' => 'BNB/BTC',
        'market' => MarketData::make('BNB/BTC', '0.008', pricePrecision: 3),
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors()[0]->code)->toBe('plan.precision')
        ->and($plan->errors()[0]->field)->toBe('spacing_value')
        ->and($plan->errors()[0]->message)->toContain('collapse');
});

it('rejects a quantity below the exchange minimum amount', function () {
    $plan = evaluateGridPlan([], [
        'market' => MarketData::make('BTC/USDT', '50000', minAmount: '0.01', minNotional: '0'),
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors()[0]->field)->toBe('order_quantity')
        ->and($plan->errors()[0]->code)->toBe('plan.minimum_amount');
});

it('rejects a notional below the exchange minimum notional', function () {
    $plan = evaluateGridPlan([], [
        'market' => MarketData::make('BTC/USDT', '50000', minAmount: '0', minNotional: '100'),
    ]);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors()[0]->field)->toBe('order_quantity')
        ->and($plan->errors()[0]->code)->toBe('plan.minimum_notional');
});

it('does not apply exchange minimums when market data is unavailable', function () {
    $plan = evaluateGridPlan();

    expect($plan->isValid())->toBeTrue();
});

it('rejects a center price at least ten times the market', function () {
    $plan = evaluateGridPlan([], ['marketPrice' => '1000']);

    expect($plan->isValid())->toBeFalse()
        ->and($plan->errors())->toHaveCount(1)
        ->and($plan->errors()[0]->code)->toBe('plan.center_price_scale')
        ->and($plan->errors()[0]->field)->toBe('center_price')
        ->and(array_map(fn ($problem) => $problem->code, $plan->warnings()))
        ->not->toContain('plan.center_price_band');
});

it('keeps a center price advisory below the off-scale threshold', function () {
    $plan = evaluateGridPlan([], ['marketPrice' => '10000']);

    expect($plan->isValid())->toBeTrue()
        ->and($plan->errors())->toBe([])
        ->and(array_map(fn ($problem) => $problem->code, $plan->warnings()))
        ->toContain('plan.center_price_band');
});

it('skips the center scale check when market data is unavailable', function () {
    $plan = evaluateGridPlan();

    expect($plan->isValid())->toBeTrue()
        ->and(array_map(fn ($problem) => $problem->code, $plan->errors()))
        ->not->toContain('plan.center_price_scale');
});

it('returns advisory warnings without blocking a valid setup', function () {
    $plan = evaluateGridPlan([], [
        'marketPrice' => '10000',
        'limits' => [
            'max_open_orders' => 4,
            'max_position_notional' => Decimal::of('100'),
        ],
    ]);

    $codes = array_map(fn ($problem) => $problem->code, $plan->warnings());

    expect($plan->isValid())->toBeTrue()
        ->and($plan->errors())->toBe([])
        ->and($codes)->toContain('plan.max_open_orders')
        ->and($codes)->toContain('plan.max_position_notional')
        ->and($codes)->toContain('plan.center_price_band')
        ->and($codes)->toContain('plan.unfunded_sells');
});
