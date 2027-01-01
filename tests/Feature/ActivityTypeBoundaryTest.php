<?php

use App\Domain\Activity\ActivityRecorder;
use App\Models\Bot;
use Illuminate\Foundation\Testing\RefreshDatabase;

uses(RefreshDatabase::class);

it('rejects engine-reserved activity types from user-facing writes', function (string $type) {
    $bot = Bot::factory()->create();

    app(ActivityRecorder::class)->recordUser($type, 'Should not be recorded.', $bot);
})->with([
    'bot.stale',
    'bot.balance_synced',
    'bot.exit_guard_triggered',
    'bot.auto_resumed',
    'order.filled',
    'order.sell_deferred',
    'orders.synced',
])->throws(InvalidArgumentException::class);

it('registers order.sell_deferred as an engine activity type', function () {
    expect(ActivityRecorder::ENGINE_TYPES)->toContain('order.sell_deferred');
});

it('accepts the user-facing activity types', function () {
    $bot = Bot::factory()->create();

    app(ActivityRecorder::class)->recordUser('bot.paused', 'Bot paused.', $bot);

    $this->assertDatabaseHas('activity_logs', [
        'bot_id' => $bot->id,
        'type' => 'bot.paused',
    ]);
});

it('accepts the archive lifecycle activity types', function (string $type) {
    $bot = Bot::factory()->create();

    app(ActivityRecorder::class)->recordUser($type, 'Archive lifecycle event.', $bot);

    $this->assertDatabaseHas('activity_logs', [
        'bot_id' => $bot->id,
        'type' => $type,
    ]);
})->with(['bot.archived', 'bot.restored']);
