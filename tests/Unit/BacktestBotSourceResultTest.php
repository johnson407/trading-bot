<?php

use App\Services\Backtest\BacktestBotSourceReason;
use App\Services\Backtest\BacktestBotSourceResult;

it('represents an ineligible source result', function (BacktestBotSourceReason $reason) {
    $result = new BacktestBotSourceResult(
        usable: false,
        reason: $reason,
        values: null,
        exchangeAllowed: false,
    );

    expect($result->usable)->toBeFalse()
        ->and($result->reason)->toBe($reason)
        ->and($result->values)->toBeNull()
        ->and($result->exchangeAllowed)->toBeFalse();
})->with([
    'guest' => BacktestBotSourceReason::Guest,
    'not owner' => BacktestBotSourceReason::NotOwner,
    'not completed' => BacktestBotSourceReason::NotCompleted,
    'unsupported snapshot' => BacktestBotSourceReason::UnsupportedSnapshot,
]);

it('represents a usable source result with derived values', function () {
    $values = ['name' => 'Momentum paper', 'strategy_key' => 'simple-grid'];
    $result = new BacktestBotSourceResult(
        usable: true,
        reason: BacktestBotSourceReason::None,
        values: $values,
        exchangeAllowed: true,
    );

    expect($result->usable)->toBeTrue()
        ->and($result->reason)->toBe(BacktestBotSourceReason::None)
        ->and($result->values)->toBe($values)
        ->and($result->exchangeAllowed)->toBeTrue();
});
