<?php

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Models\Bot;
use App\Models\Grid;
use App\Models\Order;
use App\Models\RiskLimit;
use App\Models\StrategyConfig;
use App\Models\User;
use App\Services\Exchange\ExchangeClientFactory;
use App\Services\Exchange\MarketDataResolver;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Tests\Fixtures\FakeExchangeClient;

uses(RefreshDatabase::class);

function previewPayload(array $overrides = []): array
{
    return array_replace([
        'exchange' => 'binance',
        'symbol' => 'BTC/USDT',
        'strategy_key' => 'simple-grid',
        'capital_allocation' => '1000',
        'center_price' => '50000',
        'level_count' => 3,
        'spacing_type' => 'arithmetic',
        'spacing_value' => '100',
        'order_quantity' => '0.001',
    ], $overrides);
}

function fakeMarket(): FakeExchangeClient
{
    $fake = new FakeExchangeClient(price: '50000');

    app()->instance(
        ExchangeClientFactory::class,
        new ExchangeClientFactory(overrides: ['binance' => $fake]),
    );

    return $fake;
}

it('redirects guests away from the preview', function () {
    $this->post(route('bots.preview'), previewPayload())->assertRedirect(route('login'));
});

it('does not write records when previewed repeatedly', function () {
    $user = User::factory()->create();
    fakeMarket();

    foreach (range(1, 3) as $attempt) {
        $this->actingAs($user)
            ->postJson(route('bots.preview'), previewPayload())
            ->assertOk()
            ->assertJsonPath('plan.order_count', 6);
    }

    expect(Bot::count())->toBe(0)
        ->and(Grid::count())->toBe(0)
        ->and(Order::count())->toBe(0)
        ->and(RiskLimit::count())->toBe(0);
});

it('returns the plan, limits and market data without writing records', function () {
    $user = User::factory()->create();
    fakeMarket();

    $response = $this->actingAs($user)->postJson(route('bots.preview'), previewPayload());

    $response->assertOk()
        ->assertJsonPath('plan.strategy_key', 'simple-grid')
        ->assertJsonPath('plan.order_count', 6)
        ->assertJsonPath('plan.buy_notional', '149.4')
        ->assertJsonPath('plan.sell_notional', '150.6')
        ->assertJsonPath('limits.max_open_orders', 20)
        ->assertJsonPath('market.last', '50000')
        ->assertJsonCount(6, 'plan.levels')
        ->assertJsonStructure([
            'plan' => ['levels', 'errors', 'warnings'],
            'limits' => ['max_position_notional', 'max_open_orders', 'daily_loss_limit'],
            'market' => ['last', 'price_precision', 'amount_precision', 'min_amount', 'min_notional'],
            'values',
        ]);

    expect(Bot::count())->toBe(0)
        ->and(Grid::count())->toBe(0)
        ->and(Order::count())->toBe(0)
        ->and(RiskLimit::count())->toBe(0);
});

it('rejects capital below the minimum viable floor in a preview', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make(
                'BNB/BTC',
                '0.008',
                pricePrecision: 8,
                amountPrecision: 8,
                minAmount: '0.0001',
                minNotional: '0.0001',
            ),
        );

        $response = $this->actingAs($user)
            ->postJson(route('bots.preview'), previewPayload([
                'symbol' => 'BNB/BTC',
                'center_price' => '0.008',
                'spacing_value' => '0.0001',
                'order_quantity' => '0.1',
                'capital_allocation' => '0.001',
            ]))
            ->assertOk()
            ->assertJsonPath('capital.quote', 'BTC')
            ->assertJsonPath('capital.minimum', '0.0024')
            ->assertJsonPath('capital.default', '0.003')
            ->assertJsonPath('plan.errors.0.code', 'plan.minimum_capital')
            ->assertJsonPath('plan.errors.0.field', 'capital_allocation');

        expect($response->json('plan.errors.0.message'))->toContain('0.0024 BTC');
    } finally {
        Cache::flush();
    }
});

it('accepts capital at the minimum viable floor in a preview', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make(
                'BNB/BTC',
                '0.008',
                pricePrecision: 8,
                amountPrecision: 8,
                minAmount: '0.0001',
                minNotional: '0.0001',
            ),
        );

        $this->actingAs($user)
            ->postJson(route('bots.preview'), previewPayload([
                'symbol' => 'BNB/BTC',
                'center_price' => '0.008',
                'spacing_value' => '0.0001',
                'order_quantity' => '0.1',
                'capital_allocation' => '0.0024',
            ]))
            ->assertOk()
            ->assertJsonPath('capital.minimum', '0.0024')
            ->assertJsonPath('plan.errors', []);
    } finally {
        Cache::flush();
    }
});

it('rejects an over-precision submitted distance in a preview', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'spacing_value' => '100.123',
        ]))
        ->assertUnprocessable()
        ->assertJsonValidationErrors('spacing_value');
});

it('accepts the trailing preset at a non-round center', function () {
    $user = User::factory()->create();
    $fake = new FakeExchangeClient(price: '50000.01');
    app()->instance(
        ExchangeClientFactory::class,
        new ExchangeClientFactory(overrides: ['binance' => $fake]),
    );

    $this->actingAs($user)
        ->postJson(route('bots.preview'), [
            'preset_key' => 'trailing',
            'exchange' => 'binance',
            'symbol' => 'BTC/USDT',
            'capital_allocation' => '1000',
            'center_price' => '50000.01',
        ])
        ->assertOk()
        ->assertJsonPath('values.trailing_distance', '750')
        ->assertJsonPath('plan.errors', []);
});

it('ignores over-precision fields hidden by the selected strategy', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'min_spacing' => '50.123',
            'max_spacing' => '500.123',
            'initial_spacing' => '75.123',
            'trailing_distance' => '200.123',
        ]))
        ->assertOk()
        ->assertJsonPath('plan.errors', []);
});

it('does not apply create-only capital or precision gates to edit previews', function () {
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create([
        'symbol' => 'BNB/BTC',
        'exchange' => 'binance',
        'strategy_key' => 'trailing-grid',
        'capital_allocation' => '0.001',
    ]);
    StrategyConfig::factory()->for($bot)->create([
        'strategy_key' => 'trailing-grid',
        'configuration' => [
            'center_price' => '0.008',
            'levels_per_side' => 3,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '0.0001',
            'order_quantity' => '0.1',
            'trailing_distance' => '0.000000001',
        ],
    ]);

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make(
                'BNB/BTC',
                '0.008',
                pricePrecision: 8,
                amountPrecision: 8,
                minAmount: '0.0001',
                minNotional: '0.0001',
            ),
        );

        $response = $this->actingAs($user)->postJson(route('bots.preview'), [
            'bot_id' => $bot->id,
            'exchange' => 'binance',
            'symbol' => 'BNB/BTC',
            'strategy_key' => 'trailing-grid',
            'capital_allocation' => '0.001',
            'center_price' => '0.008',
            'level_count' => 3,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '0.0001',
            'order_quantity' => '0.1',
            'trailing_distance' => '0.000000001',
        ]);

        $response->assertOk()
            ->assertJsonPath('capital', null);

        expect(collect($response->json('plan.errors'))->pluck('code'))
            ->not->toContain('plan.minimum_capital');
    } finally {
        Cache::flush();
    }
});

it('returns a preview error instead of a validation failure for invalid geometry', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'spacing_type' => 'geometric',
            'spacing_value' => '1',
        ]))
        ->assertOk()
        ->assertJsonPath('plan.errors.0.field', 'spacing_value')
        ->assertJsonCount(0, 'plan.levels');
});

it('returns a dynamic grid plan when hysteresis is valid', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'spacing_hysteresis_percent' => '12.5',
        ]))
        ->assertOk()
        ->assertJsonPath('plan.errors', [])
        ->assertJsonPath('values.spacing_hysteresis_percent', '12.5');
});

it('returns an explicit dynamic grid initial spacing in the plan', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'initial_spacing' => '75.5',
        ]))
        ->assertOk()
        ->assertJsonPath('plan.errors', [])
        ->assertJsonPath('values.initial_spacing', '75.5');
});

it('rejects malformed dynamic grid initial spacing before preview', function (string $value) {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'initial_spacing' => $value,
        ]))
        ->assertUnprocessable()
        ->assertJsonValidationErrors('initial_spacing');
})->with(['0', '.5', '20.', '1e1']);

it('rejects malformed dynamic grid spacing hysteresis before preview', function (string $value) {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'spacing_hysteresis_percent' => $value,
        ]))
        ->assertUnprocessable()
        ->assertJsonValidationErrors('spacing_hysteresis_percent');
})->with(['.5', '20.', '1e1']);

it('rejects invalid dynamic grid spacing hysteresis before preview', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'spacing_hysteresis_percent' => '91',
        ]))
        ->assertUnprocessable()
        ->assertJsonValidationErrors('spacing_hysteresis_percent');
});

it('fails closed with a 503 when the plan engine is unreachable', function () {
    config(['engine.plan_url' => 'http://127.0.0.1:1']);
    $user = User::factory()->create();
    fakeMarket();

    $response = $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload())
        ->assertStatus(503)
        ->assertJsonStructure(['message']);

    expect($response->json('message'))->toContain('plan evaluator is unavailable');
});

it('derives concrete values from a quick-setup preset', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), [
            'preset_key' => 'balanced',
            'exchange' => 'binance',
            'symbol' => 'BTC/USDT',
            'capital_allocation' => '1000',
            'center_price' => '50000',
        ])
        ->assertOk()
        ->assertJsonPath('values.strategy_key', 'simple-grid')
        ->assertJsonPath('values.level_count', 6)
        ->assertJsonPath('values.spacing_type', 'geometric')
        ->assertJsonPath('values.spacing_value', '0.004')
        ->assertJsonPath('values.order_quantity', '0.0026666666666667')
        ->assertJsonPath('plan.order_count', 12)
        ->assertJsonPath('plan.errors', []);
});

it('returns a field diff for an owned bot edit preview', function () {
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create([
        'name' => 'Old name',
        'capital_allocation' => '1000',
        'fee_rate' => '0.001',
        'tick_interval_seconds' => 60,
    ]);
    StrategyConfig::factory()->for($bot)->create([
        'strategy_key' => 'simple-grid',
        'configuration' => [
            'center_price' => '50000',
            'levels_per_side' => 3,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '100',
            'order_quantity' => '0.001',
        ],
    ]);
    fakeMarket();

    $response = $this->actingAs($user)->postJson(route('bots.preview'), previewPayload([
        'bot_id' => $bot->id,
        'name' => 'New name',
        'capital_allocation' => '1200',
        'fee_rate' => '0.002',
        'tick_interval_seconds' => 30,
        'center_price' => '51000',
        'level_count' => 4,
        'spacing_value' => '150',
        'order_quantity' => '0.002',
    ]));

    $response->assertOk()->assertJsonCount(8, 'diff');

    $diff = collect($response->json('diff'))->keyBy('key');

    expect($diff['name']['from'])->toBe('Old name')
        ->and($diff['name']['to'])->toBe('New name')
        ->and($diff['capital_allocation']['from'])->toBe('1000')
        ->and($diff['capital_allocation']['to'])->toBe('1200')
        ->and($diff['fee_rate']['from'])->toBe('0.001')
        ->and($diff['fee_rate']['to'])->toBe('0.002')
        ->and($diff['tick_interval_seconds']['from'])->toBe('60')
        ->and($diff['tick_interval_seconds']['to'])->toBe('30')
        ->and($diff['strategy.center_price']['from'])->toBe('50000')
        ->and($diff['strategy.center_price']['to'])->toBe('51000')
        ->and($diff['strategy.levels_per_side']['from'])->toBe('3')
        ->and($diff['strategy.levels_per_side']['to'])->toBe('4');
});

it('returns the field diff even when the plan engine is unavailable', function () {
    config(['engine.plan_url' => 'http://127.0.0.1:1']);
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create(['name' => 'Old name']);
    StrategyConfig::factory()->for($bot)->create([
        'strategy_key' => 'simple-grid',
        'configuration' => [
            'center_price' => '50000',
            'levels_per_side' => 3,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '100',
            'order_quantity' => '0.001',
        ],
    ]);
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload([
            'bot_id' => $bot->id,
            'name' => 'New name',
        ]))
        ->assertStatus(503)
        ->assertJsonPath('diff.0.key', 'name')
        ->assertJsonPath('diff.0.from', 'Old name')
        ->assertJsonPath('diff.0.to', 'New name');
});

it('returns an empty diff for a create preview', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload())
        ->assertOk()
        ->assertJsonPath('diff', []);
});

it('throttles preview requests', function () {
    $user = User::factory()->create();
    fakeMarket();

    foreach (range(1, 120) as $attempt) {
        $this->actingAs($user)->postJson(route('bots.preview'), previewPayload())->assertOk();
    }

    $this->actingAs($user)->postJson(route('bots.preview'), previewPayload())->assertTooManyRequests();
});

it('rejects a tick interval outside the supported range during preview', function (mixed $value) {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload(['tick_interval_seconds' => $value]))
        ->assertUnprocessable()
        ->assertJsonValidationErrors('tick_interval_seconds');
})->with([0, 3601, 'ten', 1.5]);

it('accepts the inclusive tick interval preview bounds', function (int $value) {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->postJson(route('bots.preview'), previewPayload(['tick_interval_seconds' => $value]))
        ->assertOk();
})->with([1, 3600]);
