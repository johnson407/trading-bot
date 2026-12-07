<?php

use App\Actions\CreateBot;
use App\Actions\StartBot;
use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Domain\Risk\LiveModeGuard;
use App\Domain\Risk\ValueObjects\LiveStartConfirmation;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Tests\Fixtures\FakeExchangeClient;

uses(RefreshDatabase::class);

function liveCredentialPayload(string $name = 'Second live grid', ?int $credentialId = null): array
{
    return [
        'name' => $name,
        'exchange' => 'binance',
        'exchange_credential_id' => $credentialId,
        'symbol' => 'BTC/USDT',
        'strategy_key' => 'simple-grid',
        'mode' => 'live',
        'capital_allocation' => '1000',
        'fee_rate' => '0',
        'center_price' => '50000',
        'level_count' => 6,
        'spacing_type' => 'arithmetic',
        'spacing_value' => '100',
        'order_quantity' => '0.001',
        'configuration' => [
            'center_price' => '50000',
            'level_count' => 6,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '100',
            'order_quantity' => '0.001',
        ],
    ];
}

function liveCredentialUser(): array
{
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['exchange' => 'binance']);

    return [$user, $credential];
}

function startLiveBot(Bot $bot, string $balance = '10000'): mixed
{
    config()->set('trading.live_enabled', true);

    return app(StartBot::class)->handle(
        $bot,
        new LiveStartConfirmation(LiveStartConfirmation::phrase($bot)),
        new FakeExchangeClient(quoteBalance: $balance),
    );
}

it('rejects creating a live bot when the credential already has an active live bot', function () {
    [$user, $credential] = liveCredentialUser();
    Bot::factory()->live()->running()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'First live grid',
    ]);

    expect(fn () => app(CreateBot::class)->handle($user, liveCredentialPayload(credentialId: $credential->id)))
        ->toThrow(LiveCredentialConflictException::class);
});

it('rejects a second start while the first start is still in flight', function () {
    [$user, $credential] = liveCredentialUser();
    Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'First live grid',
        'status' => 'idle',
        'desired_status' => 'running',
    ]);
    $second = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'Second live grid',
    ]);

    expect(fn () => startLiveBot($second))
        ->toThrow(LiveCredentialConflictException::class);
});

it('allows resuming the same paused live bot', function () {
    [$user, $credential] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'status' => 'paused',
        'desired_status' => 'paused',
    ]);

    $started = startLiveBot($bot);

    expect($started->desired_status->value)->toBe('running');
});

it('allows a new live bot after the previous one stops', function () {
    [$user, $credential] = liveCredentialUser();
    Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'status' => 'stopped',
        'desired_status' => 'stopped',
    ]);
    $next = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'Next live grid',
    ]);

    expect(startLiveBot($next)->desired_status->value)->toBe('running');
});

it('does not let paper bots block a live bot', function () {
    [$user, $credential] = liveCredentialUser();
    Bot::factory()->running()->count(2)->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'mode' => 'paper',
    ]);
    $live = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
    ]);

    expect(startLiveBot($live)->desired_status->value)->toBe('running');
});

it('rejects a live bot without a credential', function () {
    [$user] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => null,
    ]);

    expect(fn () => startLiveBot($bot))
        ->toThrow(LiveCredentialConflictException::class);
});

it('surfaces a create conflict as a mode validation error', function () {
    [$user, $credential] = liveCredentialUser();
    $this->mock(CreateBot::class, function ($mock): void {
        $mock->shouldReceive('handle')
            ->once()
            ->andThrow(LiveCredentialConflictException::missingCredential());
    });

    $this->actingAs($user)
        ->from(route('bots.create'))
        ->post(route('bots.store'), [
            ...liveCredentialPayload(credentialId: $credential->id),
            'live_confirmation' => 'Second live grid on binance',
        ])
        ->assertRedirect(route('bots.create'))
        ->assertSessionHasErrors('exchange_credential_id');

    expect(Bot::query()->where('name', 'Second live grid')->exists())->toBeFalse();
    expect($credential->id)->toBeInt();
});

it('surfaces a start conflict as an operator action error', function () {
    [$user, $credential] = liveCredentialUser();
    Bot::factory()->live()->running()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'First live grid',
    ]);
    $second = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
        'name' => 'Second live grid',
    ]);
    config()->set('trading.live_enabled', true);

    $this->actingAs($user)
        ->from(route('bots.show', $second))
        ->post(route('bots.start', $second), [
            'confirmation' => LiveStartConfirmation::phrase($second),
        ])
        ->assertRedirect(route('bots.show', $second))
        ->assertSessionHasErrors('action');

    expect($second->refresh()->desired_status->value)->toBe('idle');
});

it('allows a real and a testnet bot to run together on one exchange', function () {
    [$user, $real] = liveCredentialUser();
    $real->forceFill(['testnet' => false])->save();
    $testnet = ExchangeCredential::factory()->for($user)->create([
        'exchange' => 'binance',
        'label' => 'Binance testnet',
        'testnet' => true,
    ]);

    $realBot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $real->id,
        'name' => 'Real grid',
    ]);
    $testnetBot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $testnet->id,
        'name' => 'Testnet grid',
    ]);

    expect(startLiveBot($realBot)->desired_status->value)->toBe('running');
    expect(startLiveBot($testnetBot)->desired_status->value)->toBe('running');
});

it('rejects two active real bots on the same exchange', function () {
    [$user, $first] = liveCredentialUser();
    $first->forceFill(['testnet' => false])->save();
    $second = ExchangeCredential::factory()->for($user)->real()->create(['exchange' => 'binance']);

    Bot::factory()->live()->running()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $first->id,
        'name' => 'First real grid',
    ]);
    $secondBot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $second->id,
        'name' => 'Second real grid',
    ]);

    expect(fn () => startLiveBot($secondBot))
        ->toThrow(LiveCredentialConflictException::class);
});

it('collapses real and testnet into one slot when the global sandbox is on', function () {
    config()->set('trading.exchange.sandbox', true);
    config()->set('trading.live_enabled', true);

    [$user, $real] = liveCredentialUser();
    $real->forceFill(['testnet' => false])->save();
    $testnet = ExchangeCredential::factory()->for($user)->create([
        'exchange' => 'binance',
        'label' => 'Binance testnet',
        'testnet' => true,
    ]);

    $realBot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $real->id,
        'name' => 'Real grid',
    ]);
    $testnetBot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $testnet->id,
        'name' => 'Testnet grid',
    ]);

    startLiveBot($realBot);

    expect(fn () => startLiveBot($testnetBot))
        ->toThrow(LiveCredentialConflictException::class);
});

it('rejects starting a bot whose credential was revoked', function () {
    [$user, $credential] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
    ]);

    $credential->forceFill(['api_key' => '', 'api_secret' => '', 'revoked_at' => now()])->save();

    expect(fn () => startLiveBot($bot))
        ->toThrow(LiveCredentialConflictException::class);
});

it('rejects a start when the credential changes after the confirmation checks', function () {
    [$user, $credential] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
    ]);

    $this->mock(LiveModeGuard::class, function ($mock) use ($credential): void {
        $mock->shouldReceive('assertCanStart')
            ->once()
            ->andReturnUsing(function () use ($credential): void {
                $credential->forceFill(['testnet' => ! $credential->testnet])->save();
            });
    });

    expect(fn () => app(StartBot::class)->handle(
        $bot,
        new LiveStartConfirmation(LiveStartConfirmation::phrase($bot)),
    ))->toThrow(LiveCredentialConflictException::class);
});

it('allows a relabel during the start checks', function () {
    [$user, $credential] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
    ]);

    $this->mock(LiveModeGuard::class, function ($mock) use ($credential): void {
        $mock->shouldReceive('assertCanStart')
            ->once()
            ->andReturnUsing(function () use ($credential): void {
                $credential->forceFill(['label' => 'Renamed during start'])->save();
            });
    });

    $started = app(StartBot::class)->handle(
        $bot,
        new LiveStartConfirmation(LiveStartConfirmation::phrase($bot)),
    );

    expect($started->desired_status->value)->toBe('running');
});

it('rejects a start when the credential keys rotate after the confirmation checks', function () {
    [$user, $credential] = liveCredentialUser();
    $bot = Bot::factory()->live()->create([
        'user_id' => $user->id,
        'exchange_credential_id' => $credential->id,
    ]);

    $this->mock(LiveModeGuard::class, function ($mock) use ($credential): void {
        $mock->shouldReceive('assertCanStart')
            ->once()
            ->andReturnUsing(function () use ($credential): void {
                $credential->forceFill(['api_key' => 'rotated-key-'.uniqid()])->save();
            });
    });

    expect(fn () => app(StartBot::class)->handle(
        $bot,
        new LiveStartConfirmation(LiveStartConfirmation::phrase($bot)),
    ))->toThrow(LiveCredentialConflictException::class);
});
