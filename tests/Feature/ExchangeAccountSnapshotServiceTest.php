<?php

use App\Actions\DeleteExchangeCredential;
use App\Domain\Exchange\Enums\ExchangeErrorType;
use App\Domain\Exchange\Exceptions\ExchangeException;
use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Cache;
use Tests\Fixtures\FakeExchangeAccountReader;

uses(RefreshDatabase::class);

function snapshotServiceCredential(array $attributes = []): ExchangeCredential
{
    return ExchangeCredential::factory()->for(User::factory())->create(array_merge([
        'exchange' => 'binance',
        'testnet' => true,
    ], $attributes));
}

it('uses a fresh cache without calling the exchange again', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    $first = $service->read($credential);
    $second = $service->read($credential);

    expect($first->available)->toBeTrue()
        ->and($first->stale)->toBeFalse()
        ->and($second->available)->toBeTrue()
        ->and($second->stale)->toBeFalse()
        ->and($reader->calls)->toBe(1)
        ->and($service->cached($credential)?->available)->toBeTrue();
});

it('returns the cached snapshot with retry_after_seconds inside the refresh cooldown', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    $service->read($credential);
    $this->travel(2)->seconds();

    $result = $service->refresh($credential);

    expect($reader->calls)->toBe(1)
        ->and($result->available)->toBeTrue()
        ->and($result->retryAfterSeconds)->toBeGreaterThan(0)
        ->and($result->retryAfterSeconds)->toBeLessThanOrEqual(8);

    $this->travel(9)->seconds();

    $service->refresh($credential);

    expect($reader->calls)->toBe(2);
});

it('returns an explicit unavailable result for a cold cache inside the cooldown', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader(error: new RuntimeException('offline'));
    $service = new ExchangeAccountSnapshotService($reader);

    $first = $service->read($credential);
    $second = $service->read($credential);

    expect($first->available)->toBeFalse()
        ->and($first->snapshot)->toBeNull()
        ->and($first->reason)->toBe('unavailable')
        ->and($second->available)->toBeFalse()
        ->and($second->reason)->toBe('cooldown')
        ->and($second->retryAfterSeconds)->toBeGreaterThan(0)
        ->and($reader->calls)->toBe(1);
});

it('honours a seeded refresh cooldown without calling the exchange', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    Cache::put($service->cooldownKey($credential), now()->getTimestamp() + 10, 10);

    $result = $service->refresh($credential);

    expect($reader->calls)->toBe(0)
        ->and($result->available)->toBeFalse()
        ->and($result->snapshot)->toBeNull()
        ->and($result->reason)->toBe('cooldown')
        ->and($result->retryAfterSeconds)->toBeGreaterThan(0);
});

it('falls back to a bounded stale snapshot when a refresh fails', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader(error: new RuntimeException('offline'));
    $snapshot = FakeExchangeAccountReader::snapshotFor($credential, now()->toDateTimeImmutable());
    $reader->results = [$snapshot];

    $service = new ExchangeAccountSnapshotService($reader);

    $service->read($credential);
    $this->travel(40)->seconds();

    $result = $service->read($credential);

    expect($reader->calls)->toBe(2)
        ->and($result->available)->toBeTrue()
        ->and($result->stale)->toBeTrue()
        ->and($result->snapshot?->capturedAt->getTimestamp())->toBe($snapshot->capturedAt->getTimestamp())
        ->and($result->snapshot?->balances)->toHaveCount(1);
});

it('returns unavailable rather than zero balances once the stale window expires', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader(error: new RuntimeException('offline'));
    $reader->results = [FakeExchangeAccountReader::snapshotFor($credential)];

    $service = new ExchangeAccountSnapshotService($reader);

    $service->read($credential);
    $this->travel(301)->seconds();

    $result = $service->read($credential);

    expect($result->available)->toBeFalse()
        ->and($result->snapshot)->toBeNull()
        ->and($result->toArray()['snapshot'])->toBeNull()
        ->and($reader->calls)->toBe(2);
});

it('purges cached data when the credential changes or is deleted', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    $oldKey = $service->key($credential);
    $service->read($credential);

    $this->travel(2)->seconds();
    $credential->update(['api_key' => 'rotated-key', 'testnet' => false]);

    $newKey = $service->key($credential->fresh());

    expect($newKey)->not->toBe($oldKey)
        ->and($service->cached($credential->fresh()))->toBeNull();

    $service->read($credential->fresh());

    expect($reader->calls)->toBe(2);

    app(DeleteExchangeCredential::class)->handle($credential->fresh());

    expect($service->cached($credential))->toBeNull();
});

it('keeps a partial snapshot available with balances explicitly unavailable', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $reader->results = [FakeExchangeAccountReader::snapshotFor($credential, balancesAvailable: false)];

    $result = (new ExchangeAccountSnapshotService($reader))->read($credential);

    expect($result->available)->toBeTrue()
        ->and($result->snapshot?->balancesAvailable)->toBeFalse()
        ->and($result->snapshot?->balances)->toBe([])
        ->and($result->toArray()['snapshot']['balances_available'])->toBeFalse();
});

it('keeps stale entries for the configured stale window only', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    $service->read($credential);
    $this->travel(299)->seconds();

    expect($service->cached($credential))->not->toBeNull()
        ->and($service->cached($credential)?->stale)->toBeTrue();

    $this->travel(2)->seconds();

    expect($service->cached($credential))->toBeNull();
});

it('reports authentication failures without raw exchange details', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader(error: ExchangeException::make(
        ExchangeErrorType::Authentication,
        'binance',
        'accountSnapshotMarkets',
        'raw exchange body with key and secret',
    ));
    $service = new ExchangeAccountSnapshotService($reader);

    $result = $service->read($credential);

    expect($result->available)->toBeFalse()
        ->and($result->reason)->toBe('authentication')
        ->and(json_encode($result->toArray()))->not->toContain('raw exchange body')
        ->and(json_encode($result->toArray()))->not->toContain('secret');
});

it('refuses to read or cache a revoked credential', function () {
    $credential = snapshotServiceCredential(['revoked_at' => now(), 'api_key' => '', 'api_secret' => '']);
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    expect(fn () => $service->read($credential))->toThrow(InvalidArgumentException::class)
        ->and(fn () => $service->refresh($credential))->toThrow(InvalidArgumentException::class)
        ->and(fn () => $service->cached($credential))->toThrow(InvalidArgumentException::class)
        ->and($reader->calls)->toBe(0);
});

it('purges the cache when the credential is deleted through the action', function () {
    $credential = snapshotServiceCredential();
    $reader = new FakeExchangeAccountReader;
    $service = new ExchangeAccountSnapshotService($reader);

    $service->read($credential);

    expect(Cache::has($service->key($credential)))->toBeTrue();

    app(DeleteExchangeCredential::class)->handle($credential);

    expect(Cache::has($service->key($credential)))->toBeFalse()
        ->and(Cache::has($service->cooldownKey($credential)))->toBeFalse();
});
