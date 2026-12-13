<?php

use App\Actions\CreateBacktestRun;
use App\Actions\CreateBacktestRunOutcome;
use App\Actions\CreateBacktestRunResult;
use App\Domain\Backtest\Enums\BacktestStatus;
use App\Domain\Backtest\Enums\Timeframe;
use App\Models\BacktestRun;
use App\Models\Bot;
use App\Models\StrategyConfig;
use App\Models\User;
use App\Services\Engine\CommandPublisher;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Log;
use Illuminate\Validation\ValidationException;

uses(RefreshDatabase::class);

function createBacktestRunBot(User $user, array $attributes = []): Bot
{
    $bot = Bot::factory()->for($user)->create($attributes);
    StrategyConfig::factory()->for($bot)->create();

    return $bot;
}

function createBacktestRunFor(User $user, Bot $bot, ?string $name = null): CreateBacktestRunResult
{
    return app(CreateBacktestRun::class)->handle(
        $user,
        $bot,
        Timeframe::M15,
        new DateTimeImmutable('2026-01-01T00:00:00Z'),
        new DateTimeImmutable('2026-01-02T00:00:00Z'),
        $name,
    );
}

function expectValidationField(callable $callback, string $field): ValidationException
{
    try {
        $callback();
    } catch (ValidationException $exception) {
        expect($exception->errors())->toHaveKey($field);

        return $exception;
    }

    test()->fail("Expected a validation exception for [{$field}].");
}

it('queues a run and publishes the engine command', function () {
    $user = User::factory()->create();
    $bot = createBacktestRunBot($user, [
        'name' => 'Action bot',
        'fee_rate' => '0.002',
        'capital_allocation' => '1000',
    ]);

    $result = createBacktestRunFor($user, $bot);

    expect($result)->toBeInstanceOf(CreateBacktestRunResult::class)
        ->and($result->outcome)->toBe(CreateBacktestRunOutcome::Queued)
        ->and($result->run->exists)->toBeTrue()
        ->and($result->run->user_id)->toBe($user->id)
        ->and($result->run->bot_id)->toBe($bot->id)
        ->and($result->run->exchange)->toBe('binance')
        ->and($result->run->symbol)->toBe('BTC/USDT')
        ->and($result->run->strategy_key)->toBe('simple-grid')
        ->and($result->run->timeframe)->toBe('15m')
        ->and($result->run->start_at->toDateTimeString())->toBe('2026-01-01 00:00:00')
        ->and($result->run->end_at->toDateTimeString())->toBe('2026-01-02 00:00:00')
        ->and($result->run->capital_allocation)->toBe('1000.0000000000000000')
        ->and($result->run->fee_rate)->toBe('0.00200000')
        ->and($result->run->config_snapshot['bot']['name'])->toBe('Action bot')
        ->and($result->run->status)->toBe(BacktestStatus::Pending)
        ->and($result->run->progress)->toBe(0);

    $published = app(CommandPublisher::class)->ofType('backtest.run');

    expect($published)->toHaveCount(1)
        ->and($published[0]['user_id'])->toBe($user->id)
        ->and($published[0]['bot_id'])->toBe($bot->id)
        ->and($published[0]['payload']['backtest_run_id'])->toBe($result->run->id);
});

it('falls back to the bot name and defaults a missing fee rate', function () {
    $user = User::factory()->create();
    $bot = createBacktestRunBot($user, ['name' => 'Fallback bot']);
    $bot->forceFill(['fee_rate' => null]);

    $result = createBacktestRunFor($user, $bot);

    expect($result->run->name)->toBe('Fallback bot backtest')
        ->and($result->run->fee_rate)->toBe('0.00000000');
});

it('keeps an explicit name and preserves whitespace without trimming', function () {
    $user = User::factory()->create();
    $bot = createBacktestRunBot($user);

    $explicit = createBacktestRunFor($user, $bot, 'Named run');
    $empty = createBacktestRunFor($user, $bot, '');
    $whitespace = createBacktestRunFor($user, $bot, '   ');

    expect($explicit->run->name)->toBe('Named run')
        ->and($empty->run->name)->toBe($bot->name.' backtest')
        ->and($whitespace->run->name)->toBe('   ');
});

it('rejects a bot owned by another user without writing or publishing', function () {
    $user = User::factory()->create();
    $owner = User::factory()->create();
    $bot = createBacktestRunBot($owner);

    expect(fn () => createBacktestRunFor($user, $bot))
        ->toThrow(InvalidArgumentException::class, 'The selected bot does not belong to this user.');

    expect(BacktestRun::query()->count())->toBe(0)
        ->and(app(CommandPublisher::class)->commands)->toBe([]);
});

it('rejects a non-positive period on end_at without writing or publishing', function () {
    $user = User::factory()->create();
    $bot = createBacktestRunBot($user);

    $exception = expectValidationField(fn () => app(CreateBacktestRun::class)->handle(
        $user,
        $bot,
        Timeframe::M15,
        new DateTimeImmutable('2026-01-02T00:00:00Z'),
        new DateTimeImmutable('2026-01-01T00:00:00Z'),
    ), 'end_at');

    expect($exception->errors()['end_at'][0])->toBe('The end date must be after the start date.')
        ->and(BacktestRun::query()->count())->toBe(0)
        ->and(app(CommandPublisher::class)->commands)->toBe([]);
});

it('rejects a range above the candle cap on timeframe without writing or publishing', function () {
    config(['backtest.max_candles' => 10]);

    $user = User::factory()->create();
    $bot = createBacktestRunBot($user);

    $exception = expectValidationField(fn () => createBacktestRunFor($user, $bot), 'timeframe');

    expect($exception->errors()['timeframe'][0])->toContain('the limit is 10')
        ->and(BacktestRun::query()->count())->toBe(0)
        ->and(app(CommandPublisher::class)->commands)->toBe([]);
});

it('rejects a bot without a replayable strategy configuration on bot_id', function () {
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create(['strategy_key' => 'simple-grid']);

    $exception = expectValidationField(fn () => createBacktestRunFor($user, $bot), 'bot_id');

    expect($exception->errors()['bot_id'][0])->toBe('The bot has no strategy configuration to replay.')
        ->and(BacktestRun::query()->count())->toBe(0)
        ->and(app(CommandPublisher::class)->commands)->toBe([]);
});

it('rejects an unavailable strategy on bot_id', function () {
    $user = User::factory()->create();
    $bot = Bot::factory()->for($user)->create(['strategy_key' => 'unknown-strategy']);
    StrategyConfig::factory()->for($bot)->create(['strategy_key' => 'unknown-strategy']);

    $exception = expectValidationField(fn () => createBacktestRunFor($user, $bot), 'bot_id');

    expect($exception->errors()['bot_id'][0])->toBe('The bot strategy [unknown-strategy] is not available for replay.')
        ->and(BacktestRun::query()->count())->toBe(0)
        ->and(app(CommandPublisher::class)->commands)->toBe([]);
});

it('marks the run failed and returns PublishFailed when publication throws', function () {
    $user = User::factory()->create();
    $bot = createBacktestRunBot($user);
    app(CommandPublisher::class)->fail = true;
    Log::spy();

    $result = createBacktestRunFor($user, $bot);
    $run = $result->run->fresh();

    expect($result->outcome)->toBe(CreateBacktestRunOutcome::PublishFailed)
        ->and($run)->not->toBeNull()
        ->and($run->status)->toBe(BacktestStatus::Failed)
        ->and($run->error)->toBe(CreateBacktestRun::PUBLISH_FAILED_MESSAGE)
        ->and($run->finished_at)->not->toBeNull()
        ->and(app(CommandPublisher::class)->commands)->toBe([]);

    Log::shouldNotHaveReceived('error');
    Log::shouldNotHaveReceived('warning');
});
