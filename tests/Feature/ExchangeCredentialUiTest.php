<?php

use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Inertia\Testing\AssertableInertia as Assert;

uses(RefreshDatabase::class);

it('lists credentials with labels, modes, and masked keys only', function () {
    $user = User::factory()->create();
    ExchangeCredential::factory()->for($user)->create([
        'label' => 'Binance real',
        'api_key' => 'abcd1234efgh5678',
        'api_secret' => 'super-secret-value',
        'testnet' => false,
    ]);

    $response = $this->actingAs($user)->get(route('exchange-credentials.index'));
    $response->assertOk()
        ->assertInertia(fn (Assert $page) => $page
            ->component('ExchangeCredentials/Index')
            ->has('credentials', 1)
            ->where('credentials.0.label', 'Binance real')
            ->where('credentials.0.testnet', false)
            ->where('credentials.0.masked_key', 'abcd****5678')
            ->missing('credentials.0.api_secret')
            ->missing('credentials.0.api_key')
            ->etc());

    expect($response->getContent())->not->toContain('super-secret-value');
});

it('creates a second credential and updates only the selected row', function () {
    $user = User::factory()->create();

    $this->actingAs($user)->post(route('exchange-credentials.store'), [
        'exchange' => 'binance',
        'label' => 'Binance real',
        'api_key' => 'first-key-1234',
        'api_secret' => 'first-secret',
        'testnet' => false,
    ])->assertRedirect(route('exchange-credentials.index'));

    $first = ExchangeCredential::firstOrFail();

    $this->actingAs($user)->post(route('exchange-credentials.store'), [
        'exchange' => 'binance',
        'label' => 'Binance testnet',
        'api_key' => 'second-key-5678',
        'api_secret' => 'second-secret',
        'testnet' => true,
    ])->assertRedirect(route('exchange-credentials.index'));

    expect(ExchangeCredential::count())->toBe(2);

    $this->actingAs($user)->put(route('exchange-credentials.update', $first), [
        'exchange' => 'binance',
        'label' => 'Binance real renamed',
        'testnet' => false,
    ])->assertRedirect(route('exchange-credentials.index'));

    expect($first->fresh()->label)->toBe('Binance real renamed')
        ->and($first->fresh()->api_key)->toBe('first-key-1234')
        ->and(ExchangeCredential::query()->where('label', 'Binance testnet')->exists())->toBeTrue();
});

it('rejects a duplicate label in the same user account', function () {
    $user = User::factory()->create();

    $this->actingAs($user)->post(route('exchange-credentials.store'), [
        'exchange' => 'binance',
        'label' => 'Binance real',
        'api_key' => 'first-key-1234',
        'api_secret' => 'first-secret',
        'testnet' => false,
    ])->assertRedirect(route('exchange-credentials.index'));

    $this->actingAs($user)->post(route('exchange-credentials.store'), [
        'exchange' => 'binance',
        'label' => 'Binance real',
        'api_key' => 'second-key-5678',
        'api_secret' => 'second-secret',
        'testnet' => true,
    ])->assertSessionHasErrors('label');

    expect(ExchangeCredential::count())->toBe(1);
});

it('revokes a credential and keeps it in the list as history', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['label' => 'Binance testnet']);

    $this->actingAs($user)->post(route('exchange-credentials.revoke', $credential))
        ->assertRedirect(route('exchange-credentials.index'));

    expect($credential->fresh()->revoked_at)->not->toBeNull()
        ->and($credential->fresh()->api_key)->toBe('');

    $this->actingAs($user)->get(route('exchange-credentials.index'))
        ->assertInertia(fn (Assert $page) => $page
            ->where('credentials.0.revoked_at', fn ($value) => $value !== null)
            ->etc());
});

it('rejects revocation while an active live bot uses the credential', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create(['testnet' => false]);

    Bot::factory()->for($user)->live()->running()->create([
        'exchange_credential_id' => $credential->id,
    ]);

    $this->actingAs($user)->post(route('exchange-credentials.revoke', $credential))
        ->assertSessionHasErrors('credential');

    expect($credential->fresh()->revoked_at)->toBeNull();
});

it('deletes an unused credential', function () {
    $user = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($user)->create();

    $this->actingAs($user)->delete(route('exchange-credentials.destroy', $credential))
        ->assertRedirect(route('exchange-credentials.index'));

    expect(ExchangeCredential::count())->toBe(0);
});

it('denies another user access to a credential', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $credential = ExchangeCredential::factory()->for($owner)->create();

    $this->actingAs($other)->put(route('exchange-credentials.update', $credential), [
        'exchange' => 'binance',
        'label' => 'Stolen',
        'api_key' => 'attacker-key',
        'api_secret' => 'attacker-secret',
        'testnet' => true,
    ])->assertForbidden();

    expect($credential->fresh()->api_key)->not->toBe('attacker-key');
});
