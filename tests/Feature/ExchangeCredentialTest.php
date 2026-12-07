<?php

use App\Actions\DeleteExchangeCredential;
use App\Actions\RevokeExchangeCredential;
use App\Actions\SaveExchangeCredential;
use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Models\Order;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Validation\ValidationException;

uses(RefreshDatabase::class);

function saveCredential(User $user, string $label, string $key = 'abcd1234efgh5678', string $secret = 'super-secret-value', bool $testnet = true, ?ExchangeCredential $credential = null): ExchangeCredential
{
    return app(SaveExchangeCredential::class)->handle(
        user: $user,
        exchange: 'binance',
        label: $label,
        apiKey: $key,
        apiSecret: $secret,
        passphrase: 'passphrase-value',
        testnet: $testnet,
        credential: $credential,
    );
}

it('stores credentials encrypted and masks them for display', function () {
    $user = User::factory()->create();

    $credential = saveCredential($user, 'Binance testnet');

    $raw = DB::table('exchange_credentials')->where('id', $credential->id)->first();

    expect($raw->api_key)->not->toBe('abcd1234efgh5678')
        ->and($raw->api_secret)->not->toBe('super-secret-value')
        ->and($raw->passphrase)->not->toBe('passphrase-value')
        ->and($credential->toMaskedArray()['label'])->toBe('Binance testnet')
        ->and($credential->toMaskedArray()['masked_key'])->toBe('abcd****5678')
        ->and($credential->toMaskedArray())->not->toHaveKey('api_secret');
});

it('keeps real and testnet credentials for one exchange as separate rows', function () {
    $user = User::factory()->create();

    $real = saveCredential($user, 'Binance real', testnet: false);
    $testnet = saveCredential($user, 'Binance testnet', key: 'test-key-5678', testnet: true);

    expect($real->id)->not->toBe($testnet->id)
        ->and(ExchangeCredential::query()->where('user_id', $user->id)->count())->toBe(2)
        ->and(ExchangeCredential::active()->count())->toBe(2);
});

it('rejects a duplicate label for the same user', function () {
    $user = User::factory()->create();
    saveCredential($user, 'Binance real');

    expect(fn () => saveCredential($user, 'Binance real', key: 'other-key-1234'))
        ->toThrow(ValidationException::class);

    expect(ExchangeCredential::query()->count())->toBe(1);
});

it('updates only the selected credential by id', function () {
    $user = User::factory()->create();
    $first = saveCredential($user, 'First', key: 'first-key-1234', secret: 'first-secret');
    $second = saveCredential($user, 'Second', key: 'second-key-1234', secret: 'second-secret');

    $firstRaw = DB::table('exchange_credentials')->where('id', $first->id)->first();
    $secondRaw = DB::table('exchange_credentials')->where('id', $second->id)->first();

    $updated = saveCredential($user, 'First renamed', key: 'rotated-key-5678', secret: 'rotated-secret', credential: $first->fresh());

    $secondAfter = DB::table('exchange_credentials')->where('id', $second->id)->first();

    expect($updated->id)->toBe($first->id)
        ->and($updated->label)->toBe('First renamed')
        ->and($updated->api_key)->toBe('rotated-key-5678')
        ->and($secondAfter->api_key)->toBe($secondRaw->api_key)
        ->and($secondAfter->api_secret)->toBe($secondRaw->api_secret)
        ->and($secondAfter->updated_at)->toBe($secondRaw->updated_at)
        ->and($firstRaw->api_key)->not->toBe($updated->getRawOriginal('api_key'));
});

it('allows a label-only update without re-encrypting secrets', function () {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Old label');
    $before = DB::table('exchange_credentials')->where('id', $credential->id)->first();

    $updated = app(SaveExchangeCredential::class)->handle(
        user: $user,
        exchange: 'binance',
        label: 'New label',
        testnet: $credential->testnet,
        credential: $credential,
    );

    $after = DB::table('exchange_credentials')->where('id', $credential->id)->first();

    expect($updated->label)->toBe('New label')
        ->and($after->api_key)->toBe($before->api_key)
        ->and($after->api_secret)->toBe($before->api_secret);
});

it('blocks key and testnet changes while an active live bot uses the credential', function () {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Live real', testnet: false);

    Bot::factory()->for($user)->live()->running()->create([
        'exchange_credential_id' => $credential->id,
    ]);

    expect(fn () => saveCredential($user, 'Live real', key: 'new-key-9999', testnet: false, credential: $credential))
        ->toThrow(LiveCredentialConflictException::class);

    expect(fn () => saveCredential($user, 'Live real', testnet: true, credential: $credential))
        ->toThrow(LiveCredentialConflictException::class);

    expect(fn () => app(SaveExchangeCredential::class)->handle(
        user: $user,
        exchange: 'binance',
        label: 'Live real',
        passphrase: 'rotated-passphrase',
        testnet: false,
        credential: $credential,
    ))->toThrow(LiveCredentialConflictException::class);

    expect(app(SaveExchangeCredential::class)->handle(
        user: $user,
        exchange: 'binance',
        label: 'Live real renamed',
        testnet: false,
        credential: $credential,
    )->label)->toBe('Live real renamed');
});

it('blocks mutation while a stopped live bot still has outstanding orders', function (string $status) {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Live real', testnet: false);

    $bot = Bot::factory()->for($user)->live()->create([
        'exchange_credential_id' => $credential->id,
        'status' => 'stopped',
        'desired_status' => 'stopped',
    ]);
    $order = Order::factory()->for($bot)->create([
        'mode' => 'live',
        'status' => $status,
        'filled_quantity' => '0',
    ]);

    expect(fn () => saveCredential($user, 'Live real', key: 'new-key-9999', testnet: false, credential: $credential))
        ->toThrow(LiveCredentialConflictException::class);

    expect(fn () => app(SaveExchangeCredential::class)->handle(
        user: $user,
        exchange: 'binance',
        label: 'Live real',
        testnet: true,
        credential: $credential,
    ))->toThrow(LiveCredentialConflictException::class);

    expect(fn () => app(RevokeExchangeCredential::class)->handle($credential))
        ->toThrow(LiveCredentialConflictException::class);

    $order->forceFill(['status' => 'canceled'])->save();

    $updated = saveCredential($user, 'Live real', key: 'new-key-9999', testnet: false, credential: $credential->fresh());

    expect($updated->api_key)->toBe('new-key-9999')
        ->and($updated->revoked_at)->toBeNull();
})->with(['pending', 'open', 'partially_filled']);

it('rejects updates to a revoked credential', function () {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Binance testnet');

    app(RevokeExchangeCredential::class)->handle($credential);
    $revoked = $credential->fresh();

    expect(fn () => saveCredential($user, 'Restored keys', credential: $revoked))
        ->toThrow(LiveCredentialConflictException::class);

    expect($revoked->fresh()->api_key)->toBe('')
        ->and($revoked->fresh()->api_secret)->toBe('')
        ->and($revoked->fresh()->label)->toBe('Binance testnet')
        ->and($revoked->fresh()->revoked_at)->not->toBeNull();
});

it('revokes by clearing secrets and keeping the label', function () {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Binance testnet');
    $before = DB::table('exchange_credentials')->where('id', $credential->id)->first();

    $revoked = app(RevokeExchangeCredential::class)->handle($credential);
    $after = DB::table('exchange_credentials')->where('id', $credential->id)->first();

    expect($revoked->api_key)->toBe('')
        ->and($revoked->api_secret)->toBe('')
        ->and($revoked->passphrase)->toBeNull()
        ->and($revoked->revoked_at)->not->toBeNull()
        ->and($revoked->label)->toBe('Binance testnet')
        ->and($after->api_key)->not->toBe($before->api_key)
        ->and(ExchangeCredential::active()->count())->toBe(0)
        ->and(ExchangeCredential::revoked()->count())->toBe(1);
});

it('blocks revocation while a live bot is active', function () {
    $user = User::factory()->create();
    $credential = saveCredential($user, 'Binance real', testnet: false);

    Bot::factory()->for($user)->live()->create([
        'exchange_credential_id' => $credential->id,
        'status' => 'paused',
        'desired_status' => 'running',
    ]);

    expect(fn () => app(RevokeExchangeCredential::class)->handle($credential))
        ->toThrow(LiveCredentialConflictException::class);

    expect($credential->fresh()->revoked_at)->toBeNull();
});

it('deletes an unused credential but keeps one referenced by archived bot history', function () {
    $user = User::factory()->create();
    $unused = saveCredential($user, 'Unused', key: 'unused-key-1234');
    $used = saveCredential($user, 'Used', key: 'used-key-1234');

    $archived = Bot::factory()->for($user)->create(['exchange_credential_id' => $used->id]);
    $archived->delete();

    app(DeleteExchangeCredential::class)->handle($unused);

    expect(ExchangeCredential::query()->whereKey($unused->id)->exists())->toBeFalse();

    expect(fn () => app(DeleteExchangeCredential::class)->handle($used))
        ->toThrow(LiveCredentialConflictException::class);

    expect(ExchangeCredential::query()->whereKey($used->id)->exists())->toBeTrue();
});

it('creates multiple factory credentials for one user with unique labels', function () {
    $user = User::factory()->create();

    $first = ExchangeCredential::factory()->for($user)->create();
    $second = ExchangeCredential::factory()->for($user)->real()->create(['exchange' => 'binance']);

    expect($first->label)->not->toBe($second->label)
        ->and(ExchangeCredential::query()->where('user_id', $user->id)->count())->toBe(2);
});

it('never writes credential secrets to logs', function () {
    Log::spy();
    $user = User::factory()->create();

    saveCredential($user, 'Binance testnet', key: 'key-12345678', secret: 'secret-12345678');

    Log::shouldNotHaveReceived('info');
    Log::shouldNotHaveReceived('error');
});
