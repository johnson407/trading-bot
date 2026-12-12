<?php

use App\Domain\Exchange\Contracts\ExchangeClient;
use App\Domain\Exchange\ValueObjects\MarketData;
use App\Http\Requests\StoreBotRequest;
use App\Models\BacktestRun;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\Order;
use App\Models\StrategyConfig;
use App\Models\User;
use App\Services\Engine\GridPlanClient;
use App\Services\Exchange\ExchangeClientFactory;
use App\Services\Exchange\MarketDataResolver;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Inertia\Testing\AssertableInertia as Assert;
use Tests\Fixtures\FakeExchangeClient;

uses(RefreshDatabase::class);

function botPayload(array $overrides = []): array
{
    return array_replace([
        'name' => 'My BTC grid',
        'exchange' => 'binance',
        'symbol' => 'BTC/USDT',
        'strategy_key' => 'simple-grid',
        'mode' => 'paper',
        'capital_allocation' => '1000',
        'fee_rate' => '0',
        'center_price' => '50000',
        'level_count' => 6,
        'spacing_type' => 'arithmetic',
        'spacing_value' => '100',
        'order_quantity' => '0.001',
    ], $overrides);
}

it('creates a paper bot with strategy configuration and risk limits', function () {
    $user = User::factory()->create();

    $response = $this->actingAs($user)->post(route('bots.store'), botPayload());

    $response->assertRedirect(route('bots.index'));

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect($bot->name)->toBe('My BTC grid')
        ->and($bot->mode->value)->toBe('paper')
        ->and($bot->status->value)->toBe('idle')
        ->and($bot->quote_inventory)->toBe('1000.0000000000000000')
        ->and($bot->strategy_key)->toBe('simple-grid');

    expect(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration)
        ->toMatchArray([
            'center_price' => '50000',
            'levels_per_side' => 6,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '100',
            'order_quantity' => '0.001',
        ]);

    $this->assertDatabaseHas('risk_limits', ['user_id' => $user->id, 'bot_id' => null, 'scope' => 'user']);
    $this->assertDatabaseHas('activity_logs', ['bot_id' => $bot->id, 'type' => 'bot.created']);
});

it('derives quick-setup values from the preset on the server', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'preset_key' => 'balanced',
        // Stale client values must not win over the selected preset.
        'strategy_key' => 'martingale-grid',
        'level_count' => 1,
        'spacing_type' => 'arithmetic',
        'spacing_value' => '1',
        'order_quantity' => '0.5',
    ]);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertRedirect(route('bots.index'))
        ->assertSessionHasNoErrors();

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect($bot->strategy_key)->toBe('simple-grid')
        ->and(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration)
        ->toMatchArray([
            'levels_per_side' => 6,
            'spacing_type' => 'geometric',
            'spacing_value' => '0.004',
            'order_quantity' => '0.0026666666666667',
        ]);
});

it('stores the trailing preset at a non-round center', function () {
    $user = User::factory()->create();
    $fake = new FakeExchangeClient(price: '50000.01');
    app()->instance(
        ExchangeClientFactory::class,
        new ExchangeClientFactory(overrides: ['binance' => $fake]),
    );

    try {
        $this->actingAs($user)
            ->post(route('bots.store'), botPayload([
                'preset_key' => 'trailing',
                'center_price' => '50000.01',
            ]))
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();

        $bot = Bot::where('user_id', $user->id)->firstOrFail();

        expect(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration['trailing_distance'])
            ->toBe('750');
    } finally {
        Cache::flush();
    }
});

it('ignores over-precision fields hidden by the selected strategy', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BTC/USDT', '50000', pricePrecision: 2, amountPrecision: 6),
        );

        $this->actingAs($user)
            ->post(route('bots.store'), botPayload([
                'min_spacing' => '50.123',
                'max_spacing' => '500.123',
                'initial_spacing' => '75.123',
                'trailing_distance' => '200.123',
            ]))
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();
    } finally {
        Cache::flush();
    }
});

it('accepts a dynamic grid without the shared spacing fields', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertRedirect(route('bots.index'))
        ->assertSessionHasNoErrors();

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration)
        ->toMatchArray([
            'spacing_type' => 'arithmetic',
            'spacing_value' => '0',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'spacing_hysteresis_percent' => '20',
        ]);
});

it('stores an explicit dynamic grid initial spacing', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
        'initial_spacing' => '75.5',
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertRedirect(route('bots.index'))
        ->assertSessionHasNoErrors();

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration)
        ->toMatchArray(['initial_spacing' => '75.5']);
});

it('rejects malformed dynamic grid initial spacing', function (string $value) {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
        'initial_spacing' => $value,
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertSessionHasErrors('initial_spacing');
})->with(['0', '.5', '20.', '1e1']);

it('stores an explicit dynamic grid spacing hysteresis', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
        'spacing_hysteresis_percent' => '12.5',
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertRedirect(route('bots.index'))
        ->assertSessionHasNoErrors();

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect(StrategyConfig::where('bot_id', $bot->id)->firstOrFail()->configuration)
        ->toMatchArray(['spacing_hysteresis_percent' => '12.5']);
});

it('accepts the inclusive dynamic grid spacing hysteresis bounds', function () {
    $user = User::factory()->create();

    foreach (['0', '90'] as $value) {
        $payload = botPayload([
            'strategy_key' => 'dynamic-grid',
            'min_spacing' => '50',
            'max_spacing' => '500',
            'spacing_hysteresis_percent' => $value,
        ]);

        unset($payload['spacing_type'], $payload['spacing_value']);

        $this->actingAs($user)
            ->post(route('bots.store'), $payload)
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();
    }
});

it('rejects dynamic grid spacing hysteresis outside 0 to 90', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
        'spacing_hysteresis_percent' => '91',
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertSessionHasErrors('spacing_hysteresis_percent');
});

it('rejects malformed dynamic grid spacing hysteresis values', function (string $value) {
    $user = User::factory()->create();
    $payload = botPayload([
        'strategy_key' => 'dynamic-grid',
        'min_spacing' => '50',
        'max_spacing' => '500',
        'spacing_hysteresis_percent' => $value,
    ]);

    unset($payload['spacing_type'], $payload['spacing_value']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertSessionHasErrors('spacing_hysteresis_percent');
})->with(['.5', '20.', '1e1']);

it('stores the configured default tick interval for a new bot', function () {
    $user = User::factory()->create();

    $this->actingAs($user)->post(route('bots.store'), botPayload())->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->tick_interval_seconds)->toBe(10);
});

it('stores the configured tick interval override for a new bot', function () {
    config(['trading.tick.interval_seconds' => 5]);
    $user = User::factory()->create();

    $this->actingAs($user)->post(route('bots.store'), botPayload())->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->tick_interval_seconds)->toBe(5);
});

it('defaults to paper mode when mode is omitted', function () {
    $user = User::factory()->create();
    $payload = botPayload();
    unset($payload['mode']);

    $this->actingAs($user)->post(route('bots.store'), $payload)->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->mode->value)->toBe('paper');
});

it('rejects invalid creation fields', function (string $field, mixed $value) {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([$field => $value]))
        ->assertSessionHasErrors($field);

    expect(Bot::count())->toBe(0);
})->with([
    'name' => ['name', ''],
    'symbol' => ['symbol', 'BTCUSDT'],
    'strategy' => ['strategy_key', 'unknown'],
    'capital' => ['capital_allocation', '0'],
    'center' => ['center_price', '0'],
    'levels' => ['level_count', 0],
    'spacing type' => ['spacing_type', 'fibonacci'],
    'spacing' => ['spacing_value', '0'],
    'quantity' => ['order_quantity', '0'],
    'fee' => ['fee_rate', '1'],
]);

it('requires a stored credential for live mode', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['mode' => 'live']))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::count())->toBe(0);
});

it('creates a live bot when a credential exists', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'binance']);

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([
            'mode' => 'live',
            'exchange_credential_id' => $credential->id,
            'live_confirmation' => 'My BTC grid on binance',
        ]))
        ->assertRedirect(route('bots.index'));

    $bot = Bot::where('user_id', $user->id)->firstOrFail();

    expect($bot->mode->value)->toBe('live')
        ->and($bot->exchange_credential_id)->toBe($credential->id);
});

it('rejects a live bot bound to another user credential', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($owner)->create(['exchange' => 'binance']);

    $this->actingAs($other)
        ->post(route('bots.store'), botPayload([
            'mode' => 'live',
            'exchange_credential_id' => $credential->id,
            'live_confirmation' => 'My BTC grid on binance',
        ]))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::count())->toBe(0);
});

it('rejects a live bot whose credential exchange does not match', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'kraken']);

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([
            'mode' => 'live',
            'exchange_credential_id' => $credential->id,
            'live_confirmation' => 'My BTC grid on binance',
        ]))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::count())->toBe(0);
});

it('rejects a malformed credential id without a server error', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([
            'mode' => 'live',
            'exchange_credential_id' => 'not-an-id',
            'live_confirmation' => 'My BTC grid on binance',
        ]))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::count())->toBe(0);
});

it('rejects trailing and dynamic strategies without required parameters', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['strategy_key' => 'trailing-grid']))
        ->assertSessionHasErrors('trailing_distance');

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['strategy_key' => 'dynamic-grid']))
        ->assertSessionHasErrors(['min_spacing', 'max_spacing']);
});

it('rejects a martingale maximum below the order quantity', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([
            'strategy_key' => 'martingale-grid',
            'order_quantity' => '5',
            'max_order_quantity' => '1',
            'size_multiplier' => '2',
            'max_increases' => 3,
        ]))
        ->assertSessionHasErrors('max_order_quantity');

    expect(Bot::count())->toBe(0)
        ->and(StrategyConfig::count())->toBe(0);
});

it('keeps a field error for a non-numeric martingale maximum', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload([
            'strategy_key' => 'martingale-grid',
            'order_quantity' => '1',
            'max_order_quantity' => 'not-a-number',
            'size_multiplier' => '2',
            'max_increases' => 3,
        ]))
        ->assertSessionHasErrors('max_order_quantity');

    expect(Bot::count())->toBe(0);
});

it('defaults the fee rate from config when the field is omitted', function () {
    config(['trading.paper.fee_rate' => '0.0015']);
    $user = User::factory()->create();
    $payload = botPayload();
    unset($payload['fee_rate']);

    $this->actingAs($user)->post(route('bots.store'), $payload)->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->fee_rate)->toBe('0.00150000');
});

it('fails closed without persisting when the plan engine is unreachable', function () {
    config(['engine.plan_url' => 'http://127.0.0.1:1']);
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload())
        ->assertSessionHasErrors('strategy_key');

    expect(Bot::count())->toBe(0)
        ->and(StrategyConfig::count())->toBe(0);
});

it('rejects a grid that cannot be constructed', function (array $overrides, string $field) {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload($overrides))
        ->assertSessionHasErrors($field);

    expect(Bot::count())->toBe(0)
        ->and(StrategyConfig::count())->toBe(0);
})->with([
    'geometric spacing of one' => [['spacing_type' => 'geometric', 'spacing_value' => '1'], 'spacing_value'],
    'non-positive level price' => [['center_price' => '100', 'spacing_value' => '100'], 'spacing_value'],
    'duplicate level prices' => [['spacing_value' => '0.000000000000000001'], 'spacing_value'],
]);

it('rejects an order below the exchange minimum when market data is cached', function (MarketData $market) {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime('binance', $market);

        $this->actingAs($user)
            ->post(route('bots.store'), botPayload(['capital_allocation' => '6000']))
            ->assertSessionHasErrors('order_quantity');

        expect(Bot::count())->toBe(0);
    } finally {
        Cache::flush();
    }
})->with([
    'minimum amount' => [MarketData::make('BTC/USDT', '50000', minAmount: '0.01')],
    'minimum notional' => [MarketData::make('BTC/USDT', '50000', minNotional: '1000')],
]);

it('rejects a level price or quantity that rounds to zero at market precision', function (
    array $overrides,
    string $field,
    int $pricePrecision,
    int $amountPrecision,
) {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BTC/USDT', '0.03', pricePrecision: $pricePrecision, amountPrecision: $amountPrecision),
        );

        $this->actingAs($user)
            ->post(route('bots.store'), botPayload($overrides))
            ->assertSessionHasErrors($field);

        expect(Bot::count())->toBe(0);
    } finally {
        Cache::flush();
    }
})->with([
    'price' => [
        ['center_price' => '0.03', 'spacing_value' => '0.01', 'level_count' => 2],
        'spacing_value',
        0,
        8,
    ],
    'quantity' => [
        ['center_price' => '0.03', 'spacing_value' => '0.001', 'level_count' => 2, 'order_quantity' => '0.4'],
        'order_quantity',
        8,
        0,
    ],
]);

it('creates a bot when the plan only produces advisories', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime('binance', MarketData::make('BTC/USDT', '50000'));

        $payload = botPayload([
            'capital_allocation' => '24000',
            'center_price' => '100000',
            'level_count' => 12,
            'order_quantity' => '0.02',
        ]);

        $this->actingAs($user)
            ->post(route('bots.store'), $payload)
            ->assertSessionHasNoErrors()
            ->assertRedirect(route('bots.index'));

        $request = StoreBotRequest::create(route('bots.store'), 'POST', $payload);
        $request->setUserResolver(fn () => $user);
        $plan = app(GridPlanClient::class)->evaluate($request->gridPlanRequest());

        expect(array_map(fn ($problem) => $problem->code, $plan->warnings()))
            ->toContain('plan.max_open_orders', 'plan.max_position_notional', 'plan.center_price_band', 'plan.unfunded_sells')
            ->and(Bot::count())->toBe(1);
    } finally {
        Cache::flush();
    }
});

it('rejects an exchange outside the allowlist', function () {
    config(['trading.exchanges' => ['binance', 'kraken']]);
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['exchange' => 'kucoin']))
        ->assertSessionHasErrors('exchange');

    expect(Bot::count())->toBe(0);
});

it('accepts an allowlisted non-default exchange', function () {
    config(['trading.exchanges' => ['binance', 'kraken']]);
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['exchange' => 'kraken']))
        ->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->exchange)->toBe('kraken');
});

it('normalizes a lowercase and whitespace-padded symbol before validation', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $this->actingAs($user)
            ->post(route('bots.store'), botPayload([
                'name' => 'My BNB grid',
                'symbol' => ' bnb/btc ',
                'center_price' => '0.008',
                'spacing_value' => '0.0001',
                'order_quantity' => '0.001',
            ]))
            ->assertSessionHasNoErrors()
            ->assertRedirect(route('bots.index'));

        expect(Bot::where('user_id', $user->id)->firstOrFail()->symbol)->toBe('BNB/BTC');
    } finally {
        Cache::flush();
    }
});

it('rejects an invalid symbol after normalization', function (string $symbol) {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['symbol' => $symbol]))
        ->assertSessionHasErrors('symbol');

    expect(Bot::count())->toBe(0);
})->with([
    'identical assets' => ['BTC/BTC'],
    'wrong separator' => ['BNB-BTC'],
    'extra segment' => ['BNB/BTC/USDT'],
    'missing quote' => ['BNB'],
]);

it('offers only allowlisted exchanges on the create page', function () {
    config(['trading.exchanges' => ['binance', 'kraken']]);
    $user = User::factory()->create();

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertInertia(fn (Assert $page) => $page
            ->component('Bots/Create')
            ->where('exchanges', ['binance', 'kraken']));
});

it('uses the configured default exchange when none is submitted', function () {
    config(['trading.exchanges' => ['binance', 'kraken'], 'trading.default_exchange' => 'kraken']);

    $user = User::factory()->create();
    $payload = botPayload();
    unset($payload['exchange']);

    $this->actingAs($user)->post(route('bots.store'), $payload)->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->exchange)->toBe('kraken');
});

it('treats a blank exchange as the configured default', function () {
    config(['trading.exchanges' => ['binance', 'kraken'], 'trading.default_exchange' => 'kraken']);

    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['exchange' => '']))
        ->assertRedirect(route('bots.index'));

    expect(Bot::where('user_id', $user->id)->firstOrFail()->exchange)->toBe('kraken');
});

it('rejects a default exchange that is not on the allowlist', function () {
    config(['trading.exchanges' => ['binance'], 'trading.default_exchange' => 'kraken']);

    $user = User::factory()->create();
    $payload = botPayload();
    unset($payload['exchange']);

    $this->actingAs($user)
        ->post(route('bots.store'), $payload)
        ->assertSessionHasErrors('exchange');

    expect(Bot::count())->toBe(0);
});

it('keeps a BNB/BTC symbol through the plan and order attribution', function () {
    $user = User::factory()->create();
    $payload = botPayload([
        'name' => 'BNB grid',
        'symbol' => 'BNB/BTC',
        'center_price' => '0.008',
        'spacing_value' => '0.0001',
        'order_quantity' => '0.001',
    ]);

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $this->actingAs($user)
            ->post(route('bots.store'), $payload)
            ->assertSessionHasNoErrors()
            ->assertRedirect(route('bots.index'));

        $bot = Bot::where('user_id', $user->id)->firstOrFail();
        $request = StoreBotRequest::create(route('bots.store'), 'POST', $payload);
        $request->setUserResolver(fn () => $user);
        $order = Order::factory()->for($bot)->create(['price' => '0.008']);

        expect($bot->symbol)->toBe('BNB/BTC')
            ->and($request->gridPlanRequest()->symbol)->toBe('BNB/BTC')
            ->and($order->bot->symbol)->toBe('BNB/BTC');
    } finally {
        Cache::flush();
    }
});

it('rejects capital below the minimum viable floor on store', function () {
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
            ->post(route('bots.store'), botPayload([
                'symbol' => 'BNB/BTC',
                'center_price' => '0.008',
                'level_count' => 3,
                'spacing_value' => '0.0001',
                'order_quantity' => '0.1',
                'capital_allocation' => '0.001',
            ]))
            ->assertSessionHasErrors('capital_allocation');

        expect(Bot::count())->toBe(0);
    } finally {
        Cache::flush();
    }
});

it('accepts capital at the minimum viable floor on store', function () {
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
            ->post(route('bots.store'), botPayload([
                'symbol' => 'BNB/BTC',
                'center_price' => '0.008',
                'level_count' => 3,
                'spacing_value' => '0.0001',
                'order_quantity' => '0.1',
                'capital_allocation' => '0.0024',
            ]))
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();

        expect(Bot::where('user_id', $user->id)->firstOrFail()->capital_allocation)
            ->toBe('0.0024000000000000');
    } finally {
        Cache::flush();
    }
});

it('rejects an over-precision submitted distance on store', function () {
    $user = User::factory()->create();
    fakeMarket();

    $this->actingAs($user)
        ->post(route('bots.store'), botPayload(['spacing_value' => '100.123']))
        ->assertSessionHasErrors('spacing_value');

    expect(Bot::count())->toBe(0);
});

it('skips the capital floor for source-backed creation', function () {
    $user = User::factory()->create();
    $run = BacktestRun::factory()
        ->for($user)
        ->completedSource()
        ->state(function (array $attributes): array {
            $snapshot = $attributes['config_snapshot'];
            $snapshot['strategy']['configuration']['order_quantity'] = '20';

            return ['config_snapshot' => $snapshot];
        })
        ->create();
    $fake = new FakeExchangeClient(price: '100');

    app()->instance(
        ExchangeClientFactory::class,
        new ExchangeClientFactory(overrides: ['binance' => $fake]),
    );

    try {
        $this->actingAs($user)
            ->post(route('bots.store'), [
                'source_backtest_run_id' => $run->id,
                'name' => 'Source capital',
            ])
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();

        expect(Bot::where('user_id', $user->id)->firstOrFail()->capital_allocation)
            ->toBe('1000.0000000000000000');
    } finally {
        Cache::flush();
    }
});

it('skips market precision for read-only source snapshots', function () {
    $user = User::factory()->create();
    $run = BacktestRun::factory()
        ->for($user)
        ->completedSource()
        ->state(function (array $attributes): array {
            $snapshot = $attributes['config_snapshot'];
            $snapshot['strategy']['configuration']['spacing_value'] = '1.123456789';

            return ['config_snapshot' => $snapshot];
        })
        ->create();
    $fake = new FakeExchangeClient(price: '100');

    app()->instance(
        ExchangeClientFactory::class,
        new ExchangeClientFactory(overrides: ['binance' => $fake]),
    );

    try {
        $this->actingAs($user)
            ->post(route('bots.store'), [
                'source_backtest_run_id' => $run->id,
                'name' => 'Source precision',
            ])
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();
    } finally {
        Cache::flush();
    }
});

it('previews a BNB/BTC setup with its own market precision', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $this->actingAs($user)
            ->postJson(route('bots.preview'), botPayload([
                'name' => 'BNB grid',
                'symbol' => 'BNB/BTC',
                'center_price' => '0.008',
                'spacing_value' => '0.0001',
                'order_quantity' => '0.001',
            ]))
            ->assertOk()
            ->assertJsonPath('market.last', '0.008')
            ->assertJsonPath('market.price_precision', 8)
            ->assertJsonPath('market.amount_precision', 8)
            ->assertJsonPath('plan.center_price', '0.008')
            ->assertJsonPath('plan.errors', []);
    } finally {
        Cache::flush();
    }
});

it('rejects a cleared stale center price on the server', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $this->actingAs($user)
            ->postJson(route('bots.preview'), botPayload([
                'symbol' => 'BNB/BTC',
                'center_price' => '',
            ]))
            ->assertStatus(422)
            ->assertJsonValidationErrors('center_price');
    } finally {
        Cache::flush();
    }
});

it('rejects an off-scale stale center price from another symbol', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $this->actingAs($user)->postJson(route('bots.preview'), botPayload([
            'name' => 'Stale center',
            'symbol' => 'BNB/BTC',
        ]))
            ->assertOk()
            ->assertJsonPath('errors.0.code', 'plan.center_price_scale')
            ->assertJsonPath('errors.0.field', 'center_price');
    } finally {
        Cache::flush();
    }
});

it('resolves market data on a cold save and rejects an off-scale center', function () {
    $user = User::factory()->create();
    $fake = new FakeExchangeClient(price: '0.008');
    app()->instance(ExchangeClientFactory::class, new ExchangeClientFactory(overrides: ['binance' => $fake]));

    try {
        $this->actingAs($user)
            ->post(route('bots.store'), botPayload(['symbol' => 'BNB/BTC']))
            ->assertSessionHasErrors('center_price');

        expect(Bot::count())->toBe(0);
    } finally {
        Cache::flush();
    }
});

it('saves when a cold-save market fetch fails and skips the scale check', function () {
    $user = User::factory()->create();
    $client = Mockery::mock(ExchangeClient::class);
    $client->shouldReceive('market')->once()->andThrow(new RuntimeException('market data down'));
    app()->instance(ExchangeClientFactory::class, new ExchangeClientFactory(overrides: ['binance' => $client]));

    try {
        $this->actingAs($user)
            ->post(route('bots.store'), botPayload())
            ->assertRedirect(route('bots.index'))
            ->assertSessionHasNoErrors();

        expect(Bot::count())->toBe(1);
    } finally {
        Cache::flush();
    }
});

it('surfaces a moderately stale center price from another symbol as an advisory', function () {
    $user = User::factory()->create();

    try {
        app(MarketDataResolver::class)->prime(
            'binance',
            MarketData::make('BNB/BTC', '0.008', pricePrecision: 8, amountPrecision: 8),
        );

        $response = $this->actingAs($user)->postJson(route('bots.preview'), botPayload([
            'name' => 'Moderately stale center',
            'symbol' => 'BNB/BTC',
            'center_price' => '0.013',
            'level_count' => 2,
            'spacing_value' => '0.0001',
            'order_quantity' => '0.001',
        ]));

        $response->assertOk();

        expect(array_column($response->json('warnings'), 'code'))->toContain('plan.center_price_band');
        expect(array_column($response->json('errors'), 'code'))->not->toContain('plan.center_price_scale');
    } finally {
        Cache::flush();
    }
});

it('re-anchors the create form instead of submitting the fixed BTC/USDT placeholders', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertOk();

    $page = file_get_contents(resource_path('js/Pages/Bots/Create.vue'));

    expect($page)
        ->toContain("center_price: ''")
        ->toContain("spacing_value: ''")
        ->toContain("order_quantity: ''")
        ->toContain("capital_allocation: ''")
        ->toContain('placeholder="50000"')
        ->toContain('placeholder="100"')
        ->toContain('reanchorForSymbol')
        ->toContain('fetchMarketForSymbol')
        ->toContain('previousSymbol')
        ->toContain('force: true')
        ->toContain('!symbolWatcherReady.value || sourceMode.value')
        ->toContain('marketAnchoringPending')
        ->toContain('const marketPending = computed')
        ->toContain('resetPreview()')
        ->toContain('capitalMode')
        ->toContain('capitalQuote')
        ->toContain('paperCapital')
        ->toContain('setupCapitalPlan')
        ->toContain('transitionCapital')
        ->toContain('capitalAutoDerived')
        ->toContain('rederiveAutoDerived')
        ->toContain('if (form.capital_allocation !== previousCapital')
        ->toContain('setupProblems')
        ->toContain('hasSetupProblems')
        ->toContain('marketAmountPrecision')
        ->toContain('formatCapital')
        ->toContain('`Capital allocation (${quoteLabel})`')
        ->toContain('`Center price (${quoteLabel})`')
        ->toContain('`Order quantity (${baseLabel})`')
        ->toContain(':disabled="form.processing || !priceReady || marketPending || hasSetupProblems"')
        ->not->toContain("center_price: '50000'")
        ->not->toContain("capital_allocation: '1000'");
});

it('shares money configuration with the create page', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertInertia(fn (Assert $page) => $page
            ->where('money.usd_like_quotes', config('money.usd_like_quotes'))
            ->where('money.max_fraction_digits', config('money.max_fraction_digits'))
            ->where('money.default_price_fraction_digits', config('money.default_price_fraction_digits')));
});

it('shares setup capital configuration with the create page', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertInertia(fn (Assert $page) => $page
            ->where('setupCapital.quote_capital_defaults', config('bot_setup.quote_capital_defaults'))
            ->where('setupCapital.viability_buffer', config('bot_setup.viability_buffer'))
            ->where('setupCapital.default_utilization', config('bot_setup.default_utilization')));
});

it('lists only active labeled credentials on the create page', function () {
    $user = User::factory()->create();
    $active = ExchangeCredential::factory()->for($user)->real()->create([
        'exchange' => 'binance',
        'label' => 'Binance real',
        'testnet' => false,
    ]);
    ExchangeCredential::factory()->for($user)->revoked()->create([
        'exchange' => 'binance',
        'label' => 'Old revoked key',
    ]);

    $this->actingAs($user)->get(route('bots.create'))
        ->assertInertia(fn (Assert $page) => $page
            ->has('credentials', 1)
            ->where('credentials.0.id', $active->id)
            ->where('credentials.0.label', 'Binance real')
            ->where('credentials.0.testnet', false)
            ->etc());
});
