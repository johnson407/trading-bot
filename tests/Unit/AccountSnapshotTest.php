<?php

use App\Domain\Exchange\ValueObjects\AccountBalance;
use App\Domain\Exchange\ValueObjects\AccountMarket;
use App\Domain\Exchange\ValueObjects\AccountSnapshot;
use App\Domain\Exchange\ValueObjects\AccountSnapshotResult;
use Carbon\CarbonImmutable;

it('keeps unknown market minimums null instead of zero', function () {
    $market = AccountMarket::make('SHIB/USDT', 'SHIB', 'USDT');

    expect($market->minAmount)->toBeNull()
        ->and($market->minNotional)->toBeNull()
        ->and($market->toArray()['min_amount'])->toBeNull()
        ->and($market->toArray()['min_notional'])->toBeNull();
});

it('serializes account balances as decimal strings', function () {
    $balance = AccountBalance::make('USDT', '950.5', '49.5', '1000');

    expect($balance->toArray())->toBe([
        'asset' => 'USDT',
        'free' => '950.5',
        'used' => '49.5',
        'total' => '1000',
    ]);
});

it('serializes the snapshot metadata and truncation state', function () {
    $snapshot = AccountSnapshot::make(
        7,
        'binance',
        true,
        CarbonImmutable::parse('2026-11-29 12:34:56', 'UTC')->toDateTimeImmutable(),
        [AccountMarket::make('BTC/USDT', 'BTC', 'USDT')],
        [AccountBalance::make('USDT', '1000')],
        truncated: true,
    );

    expect($snapshot->toArray())
        ->toMatchArray([
            'credential_id' => 7,
            'exchange' => 'binance',
            'testnet' => true,
            'captured_at' => '2026-11-29T12:34:56+00:00',
            'balances_available' => true,
            'truncated' => true,
        ]);
});

it('serializes unavailable results without a balance snapshot', function () {
    $result = AccountSnapshotResult::unavailable('cooldown', 7);

    expect($result->toArray())->toBe([
        'available' => false,
        'stale' => false,
        'retry_after_seconds' => 7,
        'reason' => 'cooldown',
        'snapshot' => null,
    ]);
});
