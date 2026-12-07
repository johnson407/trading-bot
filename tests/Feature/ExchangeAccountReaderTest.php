<?php

use App\Domain\Exchange\Enums\ExchangeErrorType;
use App\Domain\Exchange\Exceptions\ExchangeException;
use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Exchange\CcxtExchangeAccountReader;
use ccxt\NetworkError;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Log;
use Tests\Fixtures\FakeCcxtClient;

uses(RefreshDatabase::class);

function accountCredential(array $attributes = []): ExchangeCredential
{
    return ExchangeCredential::factory()->for(User::factory())->create(array_merge([
        'exchange' => 'binance',
        'api_key' => 'reader-key-1234',
        'api_secret' => 'reader-secret-5678',
        'passphrase' => 'reader-passphrase',
        'testnet' => true,
    ], $attributes));
}

function ccxtMarket(string $symbol, array $overrides = []): array
{
    [$base, $quote] = explode('/', $symbol);

    return array_replace([
        'symbol' => $symbol,
        'base' => $base,
        'quote' => $quote,
        'active' => true,
        'spot' => true,
        'precision' => ['price' => 2, 'amount' => 6],
        'limits' => [
            'amount' => ['min' => '0.001'],
            'cost' => ['min' => '1'],
        ],
    ], $overrides);
}

it('returns active spot markets in deterministic order with nullable minimums', function () {
    $fake = new FakeCcxtClient(markets: [
        'ZEC/USDT' => ccxtMarket('ZEC/USDT', [
            'precision' => ['price' => 0.01, 'amount' => 0.000001],
            'limits' => ['amount' => ['min' => 1.0E-6], 'cost' => ['min' => null]],
        ]),
        'OLD/USDT' => ccxtMarket('OLD/USDT', ['active' => false]),
        'BTC/USD' => ccxtMarket('BTC/USD', ['spot' => false]),
        'BTC/USDT' => ccxtMarket('BTC/USDT'),
    ]);

    $reader = new CcxtExchangeAccountReader(clientFactory: fn () => $fake);
    $snapshot = $reader->snapshot(accountCredential());

    expect($snapshot->markets)->toHaveCount(2)
        ->and($snapshot->markets[0]->symbol)->toBe('BTC/USDT')
        ->and($snapshot->markets[1]->symbol)->toBe('ZEC/USDT')
        ->and($snapshot->markets[0]->pricePrecision)->toBe(2)
        ->and($snapshot->markets[0]->amountPrecision)->toBe(6)
        ->and($snapshot->markets[0]->minAmount?->toString())->toBe('0.001')
        ->and($snapshot->markets[0]->minNotional?->toString())->toBe('1')
        ->and($snapshot->markets[1]->pricePrecision)->toBe(2)
        ->and($snapshot->markets[1]->amountPrecision)->toBe(6)
        ->and($snapshot->markets[1]->minAmount?->toString())->toBe('0.000001')
        ->and($snapshot->markets[1]->minNotional)->toBeNull()
        ->and($snapshot->truncated)->toBeFalse()
        ->and($snapshot->balancesAvailable)->toBeTrue();
});

it('normalizes free used and total balances and skips zero assets', function () {
    $fake = new FakeCcxtClient(balance: [
        'free' => ['USDT' => '950.5', 'BTC' => '0.5', 'DOGE' => '0'],
        'used' => ['USDT' => '49.5', 'BTC' => '0'],
        'total' => ['USDT' => '1000', 'BTC' => '0.5', 'DOGE' => '0'],
    ]);

    $snapshot = (new CcxtExchangeAccountReader(clientFactory: fn () => $fake))
        ->snapshot(accountCredential(['exchange' => 'binance']));

    expect($snapshot->balances)->toHaveCount(2)
        ->and($snapshot->balances[0]->asset)->toBe('BTC')
        ->and($snapshot->balances[0]->free->toString())->toBe('0.5')
        ->and($snapshot->balances[0]->used->toString())->toBe('0')
        ->and($snapshot->balances[0]->total->toString())->toBe('0.5')
        ->and($snapshot->balances[1]->asset)->toBe('USDT')
        ->and($snapshot->balances[1]->free->toString())->toBe('950.5')
        ->and($snapshot->balances[1]->used->toString())->toBe('49.5')
        ->and($snapshot->balances[1]->total->toString())->toBe('1000');
});

it('applies the global sandbox switch to a real credential', function () {
    config(['trading.exchange.sandbox' => true]);

    $captured = null;
    $fake = new FakeCcxtClient;

    $reader = new CcxtExchangeAccountReader(clientFactory: function (array $options) use (&$captured, $fake) {
        $captured = $options;

        return $fake;
    });

    $snapshot = $reader->snapshot(accountCredential(['testnet' => false]));

    expect($captured['sandbox'])->toBeTrue()
        ->and($fake->sandbox)->toBeTrue()
        ->and($snapshot->testnet)->toBeTrue();
});

it('uses the credential testnet flag when the global sandbox is off', function () {
    config(['trading.exchange.sandbox' => false]);

    $captured = null;
    $fake = new FakeCcxtClient;

    $reader = new CcxtExchangeAccountReader(clientFactory: function (array $options) use (&$captured, $fake) {
        $captured = $options;

        return $fake;
    });

    $snapshot = $reader->snapshot(accountCredential(['testnet' => false]));

    expect($captured['sandbox'] ?? null)->toBeNull()
        ->and($fake->sandbox)->toBeFalse()
        ->and($snapshot->testnet)->toBeFalse();

    $captured = null;
    $fake->sandbox = false;

    $snapshot = $reader->snapshot(accountCredential(['testnet' => true]));

    expect($captured['apiKey'])->toBe('reader-key-1234')
        ->and($captured['secret'])->toBe('reader-secret-5678')
        ->and($captured['password'])->toBe('reader-passphrase')
        ->and($captured['sandbox'])->toBeTrue()
        ->and($fake->sandbox)->toBeTrue()
        ->and($snapshot->testnet)->toBeTrue();
});

it('returns a partial snapshot when only the balance read fails', function () {
    $fake = new FakeCcxtClient(
        markets: ['BTC/USDT' => ccxtMarket('BTC/USDT')],
        error: new NetworkError('raw exchange body with secret request details'),
        failMethod: 'fetch_balance',
        failures: 1,
    );

    $snapshot = (new CcxtExchangeAccountReader(clientFactory: fn () => $fake))
        ->snapshot(accountCredential());

    expect($snapshot->markets)->toHaveCount(1)
        ->and($snapshot->balances)->toBe([])
        ->and($snapshot->balancesAvailable)->toBeFalse()
        ->and($snapshot->toArray())->not->toHaveKey('api_key');
});

it('logs a balance failure without the secret or raw exchange body', function () {
    Log::spy();

    $fake = new FakeCcxtClient(
        markets: ['BTC/USDT' => ccxtMarket('BTC/USDT')],
        error: new NetworkError('raw body with reader-secret-5678 and reader-passphrase'),
        failMethod: 'fetch_balance',
        failures: 1,
    );

    (new CcxtExchangeAccountReader(clientFactory: fn () => $fake))
        ->snapshot(accountCredential());

    Log::shouldHaveReceived('debug')->withArgs(function (string $message, array $context): bool {
        $logged = $message.' '.json_encode($context);

        return ! str_contains($logged, 'reader-key-1234')
            && ! str_contains($logged, 'reader-secret-5678')
            && ! str_contains($logged, 'reader-passphrase')
            && ! str_contains($logged, 'raw body');
    });
});

it('caps the market list at the configured maximum and flags truncation', function () {
    config(['trading.account_snapshot.max_markets' => 2]);

    $fake = new FakeCcxtClient(markets: [
        'CCC/USDT' => ccxtMarket('CCC/USDT'),
        'AAA/USDT' => ccxtMarket('AAA/USDT'),
        'BBB/USDT' => ccxtMarket('BBB/USDT'),
    ]);

    $snapshot = (new CcxtExchangeAccountReader(clientFactory: fn () => $fake))
        ->snapshot(accountCredential());

    expect($snapshot->markets)->toHaveCount(2)
        ->and(array_map(fn ($market) => $market->symbol, $snapshot->markets))->toBe(['AAA/USDT', 'BBB/USDT'])
        ->and($snapshot->truncated)->toBeTrue();
});

it('maps a market load failure to a sanitized exchange exception', function () {
    $fake = new FakeCcxtClient(
        error: new NetworkError('raw exchange body with secret request details'),
        failMethod: 'load_markets',
        failures: 1,
    );

    try {
        (new CcxtExchangeAccountReader(clientFactory: fn () => $fake))
            ->snapshot(accountCredential());

        $this->fail('Expected an exchange exception.');
    } catch (ExchangeException $exception) {
        expect($exception->type)->toBe(ExchangeErrorType::Connection)
            ->and($exception->operation)->toBe('accountSnapshotMarkets');
    }
});
