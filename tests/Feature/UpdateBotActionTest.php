<?php

use App\Actions\BotUpdateInput;
use App\Actions\BotUpdateOutcome;
use App\Actions\UpdateBot;
use App\Models\ActivityLog;
use App\Models\Bot;
use App\Models\StrategyConfig;
use App\Models\User;
use App\Services\Engine\CommandPublisher;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Validation\ValidationException;
use Symfony\Component\HttpKernel\Exception\HttpException;

uses(RefreshDatabase::class);

function updateActionBot(User $user): Bot
{
    $bot = Bot::factory()->for($user)->create([
        'status' => 'idle',
        'name' => 'Action bot',
        'exchange' => 'binance',
        'symbol' => 'BTC/USDT',
        'mode' => 'paper',
        'strategy_key' => 'simple-grid',
        'capital_allocation' => '1000',
        'fee_rate' => '0.002',
        'quote_inventory' => '1000',
    ]);

    StrategyConfig::factory()->for($bot)->create([
        'strategy_key' => 'simple-grid',
        'configuration' => [
            'center_price' => '50000',
            'levels_per_side' => 6,
            'spacing_type' => 'arithmetic',
            'spacing_value' => '100',
            'order_quantity' => '0.001',
        ],
        'state' => ['version' => 1, 'data' => ['fill_count' => 3]],
    ]);

    return $bot;
}

/** @param array<string, mixed> $overrides */
function updateActionInput(Bot $bot, array $overrides = []): BotUpdateInput
{
    $configuration = $overrides['configuration'] ?? $bot->strategyConfig()->firstOrFail()->configuration;

    return new BotUpdateInput(
        name: (string) ($overrides['name'] ?? $bot->name),
        capitalAllocation: (string) ($overrides['capital_allocation'] ?? $bot->capital_allocation),
        configuration: is_array($configuration) ? $configuration : [],
        confirmRunningEdit: (bool) ($overrides['confirm_running_edit'] ?? false),
        feeRate: array_key_exists('fee_rate', $overrides) ? $overrides['fee_rate'] : null,
        feeRateProvided: array_key_exists('fee_rate', $overrides),
        tickIntervalSeconds: $overrides['tick_interval_seconds'] ?? null,
        tickIntervalProvided: array_key_exists('tick_interval_seconds', $overrides),
    );
}

it('rejects a provided null tick interval', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);

    expect(fn () => app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, ['tick_interval_seconds' => null]),
    ))->toThrow(InvalidArgumentException::class, 'A provided tick interval must not be null.');
});

it('requires confirmation for a running paper edit', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $bot->forceFill(['status' => 'running', 'mode' => 'paper'])->save();

    try {
        app(UpdateBot::class)->handle($bot, $user, updateActionInput($bot));
        $this->fail('Expected a validation exception.');
    } catch (ValidationException $exception) {
        expect($exception->errors())->toHaveKey('confirm_running_edit');
    }
});

it('rejects an actor that cannot update the bot', function () {
    $owner = User::factory()->create();
    $other = User::factory()->create();
    $bot = updateActionBot($owner);

    try {
        app(UpdateBot::class)->handle($bot, $other, updateActionInput($bot));
        $this->fail('Expected a forbidden response.');
    } catch (HttpException $exception) {
        expect($exception->getStatusCode())->toBe(403);
    }
});

it('returns noop without writing, auditing, or publishing for an unchanged edit', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $publisher = app(CommandPublisher::class);

    $outcome = app(UpdateBot::class)->handle($bot, $user, updateActionInput($bot));

    expect($outcome)->toBe(BotUpdateOutcome::Noop)
        ->and($bot->fresh()->name)->toBe('Action bot')
        ->and(ActivityLog::query()->where('bot_id', $bot->id)->where('type', 'bot.updated')->count())->toBe(0)
        ->and($publisher->ofType('bot.config'))->toBe([]);
});

it('updates and audits a name-only edit without publishing', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $publisher = app(CommandPublisher::class);

    $outcome = app(UpdateBot::class)->handle($bot, $user, updateActionInput($bot, ['name' => 'Renamed']));

    $activity = ActivityLog::query()
        ->where('bot_id', $bot->id)
        ->where('type', 'bot.updated')
        ->firstOrFail();

    expect($outcome)->toBe(BotUpdateOutcome::Updated)
        ->and($bot->fresh()->name)->toBe('Renamed')
        ->and($bot->fresh()->reconcile_pending)->toBeFalse()
        ->and($bot->fresh()->strategy_reset_pending)->toBeFalse()
        ->and(collect($activity->context['diff'])->pluck('key')->all())->toBe(['name'])
        ->and($publisher->ofType('bot.config'))->toBe([]);
});

it('marks a strategy reset and publishes when a structural edit is made to an idle bot', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $configuration = $bot->strategyConfig()->firstOrFail()->configuration;
    $configuration['center_price'] = '60000';
    $publisher = app(CommandPublisher::class);

    $outcome = app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, ['configuration' => $configuration]),
    );

    $activity = ActivityLog::query()
        ->where('bot_id', $bot->id)
        ->where('type', 'bot.updated')
        ->firstOrFail();

    expect($outcome)->toBe(BotUpdateOutcome::StrategyReset)
        ->and($bot->fresh()->strategy_reset_pending)->toBeTrue()
        ->and($bot->fresh()->reconcile_pending)->toBeFalse()
        ->and($bot->strategyConfig()->firstOrFail()->configuration['center_price'])->toBe('60000')
        ->and($publisher->ofType('bot.config'))->toHaveCount(1)
        ->and($publisher->ofType('bot.config')[0]['payload'])->toBe(['strategy_reset' => true])
        ->and($activity->context['strategy_reset'])->toBeTrue()
        ->and($activity->context['reconcile'])->toBeFalse();
});

it('reconciles and publishes when a running paper structural edit is confirmed', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $bot->forceFill(['status' => 'running', 'mode' => 'paper'])->save();
    $configuration = $bot->strategyConfig()->firstOrFail()->configuration;
    $configuration['center_price'] = '60000';
    $publisher = app(CommandPublisher::class);

    $outcome = app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, [
            'configuration' => $configuration,
            'confirm_running_edit' => true,
        ]),
    );

    $activity = ActivityLog::query()
        ->where('bot_id', $bot->id)
        ->where('type', 'bot.updated')
        ->firstOrFail();

    expect($outcome)->toBe(BotUpdateOutcome::Reconcile)
        ->and($bot->fresh()->reconcile_pending)->toBeTrue()
        ->and($bot->fresh()->strategy_reset_pending)->toBeFalse()
        ->and($publisher->ofType('bot.config'))->toHaveCount(1)
        ->and($publisher->ofType('bot.config')[0]['payload'])->toBe(['strategy_reset' => true, 'reconcile' => true])
        ->and($activity->context['reconcile'])->toBeTrue()
        ->and($activity->context['strategy_reset'])->toBeTrue();
});

it('reports a failed reconcile publication while leaving the pending flag set', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $bot->forceFill(['status' => 'running', 'mode' => 'paper'])->save();
    $publisher = app(CommandPublisher::class);
    $publisher->fail = true;

    $outcome = app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, [
            'capital_allocation' => '1500',
            'confirm_running_edit' => true,
        ]),
    );

    expect($outcome)->toBe(BotUpdateOutcome::ReconcilePublishFailed)
        ->and($bot->fresh()->reconcile_pending)->toBeTrue()
        ->and($publisher->ofType('bot.config'))->toBe([]);
});

it('reports a failed strategy reset publication while leaving the pending flag set', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $configuration = $bot->strategyConfig()->firstOrFail()->configuration;
    $configuration['center_price'] = '60000';
    $publisher = app(CommandPublisher::class);
    $publisher->fail = true;

    $outcome = app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, ['configuration' => $configuration]),
    );

    expect($outcome)->toBe(BotUpdateOutcome::StrategyResetPublishFailed)
        ->and($bot->fresh()->strategy_reset_pending)->toBeTrue()
        ->and($publisher->ofType('bot.config'))->toBe([]);
});

it('returns updated without publishing for a running paper bot with only a strategy reset pending and an unchanged edit', function () {
    $user = User::factory()->create();
    $bot = updateActionBot($user);
    $bot->forceFill([
        'status' => 'running',
        'mode' => 'paper',
        'strategy_reset_pending' => true,
    ])->save();
    $publisher = app(CommandPublisher::class);

    $outcome = app(UpdateBot::class)->handle(
        $bot,
        $user,
        updateActionInput($bot, ['confirm_running_edit' => true]),
    );

    expect($outcome)->toBe(BotUpdateOutcome::Updated)
        ->and($bot->fresh()->strategy_reset_pending)->toBeTrue()
        ->and(ActivityLog::query()->where('bot_id', $bot->id)->where('type', 'bot.updated')->count())->toBe(0)
        ->and($publisher->ofType('bot.config'))->toBe([]);
});
