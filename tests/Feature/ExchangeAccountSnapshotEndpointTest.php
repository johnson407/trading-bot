<?php

use App\Domain\Exchange\Contracts\ExchangeAccountReader;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\RateLimiter;
use Inertia\Testing\AssertableInertia as Assert;
use Tests\Fixtures\FakeExchangeAccountReader;

uses(RefreshDatabase::class);

function snapshotBotPayload(array $overrides = []): array
{
    return array_replace([
        'name' => 'Snapshot grid',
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

it('returns a sanitized snapshot to the credential owner', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create([
        'exchange' => 'binance',
        'api_key' => 'owner-key-1234',
        'api_secret' => 'owner-secret-5678',
        'passphrase' => 'owner-passphrase',
        'testnet' => true,
    ]);

    $this->app->instance(ExchangeAccountReader::class, new FakeExchangeAccountReader);

    $response = $this->actingAs($user)
        ->get(route('exchange-credentials.account-snapshot', $credential))
        ->assertOk()
        ->assertHeader('Cache-Control', 'no-store, private')
        ->assertJsonPath('available', true)
        ->assertJsonPath('stale', false)
        ->assertJsonPath('snapshot.credential_id', $credential->id)
        ->assertJsonPath('snapshot.exchange', 'binance')
        ->assertJsonPath('snapshot.testnet', true)
        ->assertJsonPath('snapshot.balances_available', true)
        ->assertJsonPath('snapshot.truncated', false)
        ->assertJsonPath('snapshot.markets.0.symbol', 'BTC/USDT')
        ->assertJsonPath('snapshot.markets.0.min_amount', '0.000001')
        ->assertJsonPath('snapshot.markets.0.min_notional', '1')
        ->assertJsonPath('snapshot.balances.0.asset', 'USDT')
        ->assertJsonPath('snapshot.balances.0.free', '1000');

    $content = $response->getContent();

    expect($content)->not->toContain('owner-key-1234')
        ->and($content)->not->toContain('owner-secret-5678')
        ->and($content)->not->toContain('owner-passphrase');
});

it('denies another user without exposing account data', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($owner)->create([
        'api_key' => 'owner-key-1234',
        'api_secret' => 'owner-secret-5678',
    ]);

    $this->app->instance(ExchangeAccountReader::class, new FakeExchangeAccountReader);

    $response = $this->actingAs($other)
        ->get(route('exchange-credentials.account-snapshot', $credential))
        ->assertForbidden();

    expect($response->getContent())->not->toContain('owner-key-1234')
        ->and($response->getContent())->not->toContain('USDT');
});

it('refreshes through the endpoint and then reports the cooldown', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'binance']);
    $reader = new FakeExchangeAccountReader;

    $this->app->instance(ExchangeAccountReader::class, $reader);

    $this->actingAs($user)
        ->post(route('exchange-credentials.account-snapshot.refresh', $credential))
        ->assertOk()
        ->assertJsonPath('available', true);

    expect($reader->calls)->toBe(1);

    $this->travel(2)->seconds();

    $this->actingAs($user)
        ->post(route('exchange-credentials.account-snapshot.refresh', $credential))
        ->assertOk()
        ->assertJsonPath('available', true)
        ->assertJsonPath('retry_after_seconds', 8);

    expect($reader->calls)->toBe(1);
});

it('does not call a private exchange when the create page has a cold cache', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create([
        'exchange' => 'binance',
        'api_key' => 'owner-key-1234',
        'api_secret' => 'owner-secret-5678',
        'testnet' => true,
    ]);
    $reader = new FakeExchangeAccountReader;

    $this->app->instance(ExchangeAccountReader::class, $reader);

    $response = $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertOk()
        ->assertInertia(fn (Assert $page) => $page
            ->component('Bots/Create')
            ->where('snapshot', null)
            ->has('credentials', 1)
            ->where('credentials.0.id', $credential->id)
            ->where('credentials.0.exchange', 'binance')
            ->where('credentials.0.testnet', true)
            ->missing('credentials.0.api_key')
            ->missing('credentials.0.api_secret')
            ->missing('credentials.0.passphrase')
            ->missing('credentials.0.masked_key'));

    expect($reader->calls)->toBe(0)
        ->and($response->getContent())->not->toContain('owner-key-1234')
        ->and($response->getContent())->not->toContain('owner-secret-5678');
});

it('attaches only an already-cached snapshot for the default exchange to the create page', function () {
    config(['trading.default_exchange' => 'binance']);

    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'binance']);
    $other = ExchangeCredential::factory()->for($user)->create(['exchange' => 'kraken']);

    $reader = new FakeExchangeAccountReader;
    $this->app->instance(ExchangeAccountReader::class, $reader);

    app(ExchangeAccountSnapshotService::class)->read($credential);

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertOk()
        ->assertInertia(fn (Assert $page) => $page
            ->where('snapshot.available', true)
            ->where('snapshot.snapshot.credential_id', $credential->id)
            ->has('credentials', 2)
            ->where('credentials.0.id', $credential->id)
            ->where('credentials.1.id', $other->id));

    expect($reader->calls)->toBe(1);
});

it('omits the snapshot when the owner has no credential for the default exchange', function () {
    config(['trading.default_exchange' => 'binance']);

    $user = User::factory()->create();
    ExchangeCredential::factory()->for($user)->create(['exchange' => 'kraken']);

    $this->app->instance(ExchangeAccountReader::class, new FakeExchangeAccountReader);

    $this->actingAs($user)
        ->get(route('bots.create'))
        ->assertOk()
        ->assertInertia(fn (Assert $page) => $page
            ->where('snapshot', null)
            ->has('credentials', 1)
            ->where('credentials.0.exchange', 'kraken'));
});

it('does not let browser-supplied balances bypass live credential checks', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), snapshotBotPayload([
            'mode' => 'live',
            'live_confirmation' => 'Snapshot grid on binance',
            'balance' => '1000000',
            'balances' => ['USDT' => ['free' => '1000000']],
            'account_snapshot' => ['balances' => [['asset' => 'USDT', 'free' => '1000000']]],
        ]))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::count())->toBe(0);
});

it('does not let snapshot metadata bypass plan validation', function () {
    $user = User::factory()->create();

    $this->actingAs($user)
        ->post(route('bots.store'), snapshotBotPayload([
            'spacing_type' => 'geometric',
            'spacing_value' => '1',
            'account_snapshot' => [
                'markets' => [['symbol' => 'BTC/USDT', 'min_amount' => null, 'min_notional' => null]],
                'capital' => '1000000',
            ],
        ]))
        ->assertSessionHasErrors('spacing_value');

    expect(Bot::count())->toBe(0);
});

it('throttles account snapshot requests per user', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'binance']);

    RateLimiter::clear((string) $user->id);
    $this->app->instance(ExchangeAccountReader::class, new FakeExchangeAccountReader);

    for ($i = 0; $i < 30; $i++) {
        $this->actingAs($user)
            ->get(route('exchange-credentials.account-snapshot', $credential))
            ->assertOk();
    }

    $this->actingAs($user)
        ->get(route('exchange-credentials.account-snapshot', $credential))
        ->assertStatus(429);
});

it('does not serve a snapshot for a revoked credential', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->revoked()->create();

    $this->actingAs($user)
        ->get(route('exchange-credentials.account-snapshot', $credential))
        ->assertNotFound();
});

it('redirects away from editing a revoked credential', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->revoked()->create();

    $this->actingAs($user)
        ->get(route('exchange-credentials.edit', $credential))
        ->assertRedirect(route('exchange-credentials.index'));
});
