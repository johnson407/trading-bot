<?php

use App\Domain\Strategy\StrategyRegistry;
use App\Models\BacktestRun;
use App\Models\User;
use App\Services\Backtest\BacktestBotPrefill;
use App\Services\Backtest\BacktestBotSource;
use App\Services\Backtest\BacktestBotSourceReason;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Foundation\Testing\RefreshDatabase;

uses(RefreshDatabase::class);

it('finds only runs owned by the user', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();
    $source = app(BacktestBotSource::class);

    expect($source->find($owner, $run->id)->id)->toBe($run->id);

    expect(fn () => $source->find($other, $run->id))
        ->toThrow(ModelNotFoundException::class);

    $run->delete();

    expect(fn () => $source->find($owner, $run->id))
        ->toThrow(ModelNotFoundException::class);
});

it('reports why a source run cannot be used', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();
    $pending = BacktestRun::factory()->for($owner)->create();

    $base = BacktestRun::factory()->for($owner)->completedSource()->create();
    $snapshot = $base->config_snapshot;
    unset($snapshot['strategy']['configuration']);
    $unsupported = BacktestRun::factory()->for($owner)->completedSource()->create([
        'config_snapshot' => $snapshot,
    ]);

    $source = app(BacktestBotSource::class);

    $guest = $source->evaluate($run, null);
    $notOwner = $source->evaluate($run, $other);
    $notCompleted = $source->evaluate($pending, $owner);
    $unsupportedResult = $source->evaluate($unsupported, $owner);

    expect($guest->usable)->toBeFalse()
        ->and($guest->reason)->toBe(BacktestBotSourceReason::Guest)
        ->and($guest->values)->toBeNull()
        ->and($guest->exchangeAllowed)->toBeTrue()
        ->and($notOwner->usable)->toBeFalse()
        ->and($notOwner->reason)->toBe(BacktestBotSourceReason::NotOwner)
        ->and($notOwner->values)->toBeNull()
        ->and($notCompleted->usable)->toBeFalse()
        ->and($notCompleted->reason)->toBe(BacktestBotSourceReason::NotCompleted)
        ->and($notCompleted->values)->toBeNull()
        ->and($unsupportedResult->usable)->toBeFalse()
        ->and($unsupportedResult->reason)->toBe(BacktestBotSourceReason::UnsupportedSnapshot)
        ->and($unsupportedResult->values)->toBeNull();
});

it('returns derived values for a usable source run', function () {
    $owner = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create(['name' => 'Momentum']);
    $source = app(BacktestBotSource::class);

    $result = $source->evaluate($run, $owner);

    expect($result->usable)->toBeTrue()
        ->and($result->reason)->toBe(BacktestBotSourceReason::None)
        ->and($result->exchangeAllowed)->toBeTrue()
        ->and($result->values['source_backtest_run_id'])->toBe($run->id)
        ->and($result->values['name'])->toBe('Momentum paper')
        ->and($result->values['strategy_key'])->toBe('simple-grid');
});

it('can omit derived values for resource serialization', function () {
    $owner = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();
    $source = app(BacktestBotSource::class);

    $result = $source->evaluate($run, $owner, withValues: false);

    expect($result->usable)->toBeTrue()
        ->and($result->values)->toBeNull();
});

it('reports an exchange outside the allowlist without making the source unusable', function () {
    config(['trading.exchanges' => ['kraken']]);

    $owner = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();
    $source = app(BacktestBotSource::class);

    $result = $source->evaluate($run, $owner);

    expect($result->usable)->toBeTrue()
        ->and($result->exchangeAllowed)->toBeFalse()
        ->and($result->values)->not->toBeNull();
});

it('only allows bot creation for a usable run with an allowed exchange and registered column strategy', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();
    $pending = BacktestRun::factory()->for($owner)->create();
    $source = app(BacktestBotSource::class);

    expect($source->canCreate($run, $owner))->toBeTrue()
        ->and($source->canCreate($run, null))->toBeFalse()
        ->and($source->canCreate($run, $other))->toBeFalse()
        ->and($source->canCreate($pending, $owner))->toBeFalse();

    $unregistered = BacktestRun::factory()->for($owner)->completedSource()->create();
    $unregistered->forceFill(['strategy_key' => 'unknown-grid'])->save();

    expect($source->evaluate($unregistered, $owner)->usable)->toBeTrue()
        ->and($source->canCreate($unregistered, $owner))->toBeFalse();

    config(['trading.exchanges' => ['kraken']]);

    expect($source->canCreate($run, $owner))->toBeFalse();
});

it('does not derive values when checking resource eligibility', function () {
    $owner = User::factory()->create();
    $run = BacktestRun::factory()->for($owner)->completedSource()->create();

    $prefill = Mockery::mock(BacktestBotPrefill::class);
    $prefill->shouldReceive('supports')
        ->once()
        ->with($run->config_snapshot)
        ->andReturnTrue();
    $prefill->shouldNotReceive('fromRun');

    $source = new BacktestBotSource($prefill, app(StrategyRegistry::class));

    expect($source->canCreate($run, $owner))->toBeTrue();
});
