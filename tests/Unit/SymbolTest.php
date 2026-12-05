<?php

use App\Domain\Support\Symbol;

it('normalizes surrounding whitespace and casing', function () {
    expect(Symbol::normalize(' bnb/btc '))->toBe('BNB/BTC')
        ->and(Symbol::normalize('eth/usdt'))->toBe('ETH/USDT')
        ->and(Symbol::normalize('BNB/BTC'))->toBe('BNB/BTC');
});

it('parses base and quote assets', function () {
    $parsed = Symbol::parse('bnb/btc');

    expect($parsed->base)->toBe('BNB')
        ->and($parsed->quote)->toBe('BTC')
        ->and($parsed->canonical())->toBe('BNB/BTC')
        ->and(Symbol::base('BNB/BTC'))->toBe('BNB')
        ->and(Symbol::quote('BNB/BTC'))->toBe('BTC');
});

it('derives a non-USDT quote asset without falling back', function () {
    expect(Symbol::quote('BNB/BTC'))->toBe('BTC')
        ->and(Symbol::quote('ETH/USDC'))->toBe('USDC');
});

it('validates symbols', function () {
    expect(Symbol::isValid('BNB/BTC'))->toBeTrue()
        ->and(Symbol::isValid(' bnb/btc '))->toBeTrue()
        ->and(Symbol::isValid('BNB'))->toBeFalse()
        ->and(Symbol::isValid('BNB/BTC/USDT'))->toBeFalse();
});

it('rejects malformed symbols', function (string $symbol) {
    expect(fn () => Symbol::parse($symbol))->toThrow(InvalidArgumentException::class);
})->with([
    'missing quote' => 'BNB',
    'empty quote' => 'BNB/',
    'empty base' => '/BTC',
    'extra separator' => 'BNB/BTC/USDT',
    'unsupported character' => 'BNB-BTC',
    'too short base' => 'B/BTC',
    'too long quote' => 'BNB/ABCDEFGHIJKLM',
    'identical assets' => 'BTC/BTC',
    'internal whitespace' => 'BNB / BTC',
]);

it('converts to venue symbol representations', function () {
    expect(Symbol::binance('bnb/btc'))->toBe('BNBBTC')
        ->and(Symbol::max('BNB/BTC'))->toBe('bnbbtc');
});
