<?php

use App\Domain\Analytics\EquityHistory;
use App\Models\EquitySnapshot;
use App\Models\User;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Carbon;

uses(RefreshDatabase::class);

function historyPoint(User $user, Carbon $at, string $equity): EquitySnapshot
{
    return EquitySnapshot::factory()->for($user)->at($at->toDateTimeString())->create([
        'equity' => $equity,
    ]);
}

it('returns chronological points and full-range metrics', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    historyPoint($user, now()->subDays(2), '100');
    historyPoint($user, now()->subDay(), '120');
    historyPoint($user, now(), '90');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect(array_column($history['points'], 'equity'))->toBe([
        '100.0000000000000000',
        '120.0000000000000000',
        '90.0000000000000000',
    ])
        ->and($history['metrics'])->toMatchArray([
            'period_return' => '-10.00',
            'peak_equity' => '120.0000000000000000',
            'max_drawdown' => '25.00',
        ])
        ->and($history['range_days'])->toBe(7)
        ->and($history['available_ranges'])->toBe([7, 30, 90])
        ->and($history['has_history'])->toBeTrue()
        ->and($history['collecting'])->toBeFalse()
        ->and($history['latest']['equity'])->toBe('90.0000000000000000')
        ->and($history)->toHaveKey('legacy_count')
        ->and($history['legacy_count'])->toBe(0)
        ->and($history['series'])->toHaveCount(1)
        ->and($history['series'][0]['quote_asset'])->toBe('USDT')
        ->and(array_column($history['series'][0]['points'], 'equity'))->toBe([
            '100.0000000000000000',
            '120.0000000000000000',
            '90.0000000000000000',
        ])
        ->and($history['series'][0]['metrics']['period_return'])->toBe('-10.00');
});

it('returns a separate series and metrics for each quote asset', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    EquitySnapshot::factory()->for($user)->at(now()->subDays(2)->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '1000']);
    EquitySnapshot::factory()->for($user)->at(now()->subDay()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '1100']);
    EquitySnapshot::factory()->for($user)->at(now()->subDays(2)->toDateTimeString())
        ->create(['quote_asset' => 'BTC', 'equity' => '0.5']);
    EquitySnapshot::factory()->for($user)->at(now()->subDay()->toDateTimeString())
        ->create(['quote_asset' => 'BTC', 'equity' => '0.4']);

    $history = app(EquityHistory::class)->forUser($user, 7);
    $series = collect($history['series'])->keyBy('quote_asset');

    expect($history['series'])->toHaveCount(2)
        ->and($series['USDT']['metrics']['period_return'])->toBe('10.00')
        ->and($series['USDT']['points'])->toHaveCount(2)
        ->and($series['USDT']['latest']['equity'])->toBe('1100.0000000000000000')
        ->and($series['BTC']['metrics']['period_return'])->toBe('-20.00')
        ->and($series['BTC']['metrics']['max_drawdown'])->toBe('20.00')
        ->and($series['BTC']['points'])->toHaveCount(2)
        ->and($series['BTC']['latest']['equity'])->toBe('0.4000000000000000')
        ->and($history['points'])->toBe([])
        ->and($history['metrics'])->toBeNull()
        ->and($history['latest'])->toBeNull();
});

it('keeps each series latest time independent when they differ', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    EquitySnapshot::factory()->for($user)->at(now()->subDay()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '1000']);
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '1100']);
    EquitySnapshot::factory()->for($user)->at(now()->subHours(3)->toDateTimeString())
        ->create(['quote_asset' => 'BTC', 'equity' => '0.5']);
    EquitySnapshot::factory()->for($user)->at(now()->subHour()->toDateTimeString())
        ->create(['quote_asset' => 'BTC', 'equity' => '0.4']);

    $history = app(EquityHistory::class)->forUser($user, 7);
    $series = collect($history['series'])->keyBy('quote_asset');

    expect($series['USDT']['latest']['at'])->toBe(now()->toIso8601String())
        ->and($series['BTC']['latest']['at'])->toBe(now()->subHour()->toIso8601String())
        ->and($series['USDT']['latest']['at'])->not->toBe($series['BTC']['latest']['at']);
});

it('reports a single point per quote series without metrics', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '1000']);
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())
        ->create(['quote_asset' => 'BTC', 'equity' => '0.5']);

    $history = app(EquityHistory::class)->forUser($user, 7);
    $series = collect($history['series'])->keyBy('quote_asset');

    expect($series['USDT']['collecting'])->toBeTrue()
        ->and($series['USDT']['metrics'])->toBeNull()
        ->and($series['USDT']['points'])->toHaveCount(1)
        ->and($series['BTC']['collecting'])->toBeTrue()
        ->and($series['BTC']['metrics'])->toBeNull()
        ->and($series['BTC']['points'])->toHaveCount(1);
});

it('excludes legacy rows from every series and reports their count', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    EquitySnapshot::factory()->for($user)->at(now()->subDay()->toDateTimeString())->legacy()
        ->create(['equity' => '9999']);
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())->legacy()
        ->create(['equity' => '99999']);
    EquitySnapshot::factory()->for($user)->at(now()->subDay()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '100']);
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())
        ->create(['quote_asset' => 'USDT', 'equity' => '110']);

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['legacy_count'])->toBe(2)
        ->and($history['series'])->toHaveCount(1)
        ->and($history['series'][0]['quote_asset'])->toBe('USDT')
        ->and(array_column($history['series'][0]['points'], 'equity'))->toBe([
            '100.0000000000000000',
            '110.0000000000000000',
        ])
        ->and($history['latest']['equity'])->toBe('110.0000000000000000');

    $legacy = EquitySnapshot::query()->whereNull('quote_asset')->get();
    expect($legacy)->toHaveCount(2)
        ->and($legacy->pluck('quote_asset')->unique()->all())->toBe([null]);
});

it('reports legacy rows even when no per-quote series exists', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    EquitySnapshot::factory()->for($user)->at(now()->toDateTimeString())->legacy()->create();

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['legacy_count'])->toBe(1)
        ->and($history['series'])->toBe([])
        ->and($history['has_history'])->toBeFalse()
        ->and($history['latest'])->toBeNull();
});

it('excludes snapshots older than the requested range', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    historyPoint($user, now()->subDays(10), '50');
    historyPoint($user, now()->subDays(2), '100');
    historyPoint($user, now(), '110');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['points'])->toHaveCount(2)
        ->and($history['metrics']['period_return'])->toBe('10.00')
        ->and($history['metrics']['peak_equity'])->toBe('110.0000000000000000');
});

it('downsamples the chart while computing metrics from the full range', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));
    config(['analytics.chart_points' => 5]);

    $user = User::factory()->create();
    $values = ['100', '110', '90', '130', '120', '140', '80', '150', '160', '100'];

    foreach ($values as $index => $value) {
        historyPoint($user, now()->subDays(9 - $index), $value);
    }

    $history = app(EquityHistory::class)->forUser($user, 30);

    expect($history['points'])->toHaveCount(5)
        ->and($history['points'][0]['equity'])->toBe('100.0000000000000000')
        ->and($history['points'][4]['equity'])->toBe('100.0000000000000000')
        ->and($history['metrics']['peak_equity'])->toBe('160.0000000000000000')
        ->and($history['metrics']['max_drawdown'])->toBe('42.86');
});

it('reports a single point as collecting without metrics', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    historyPoint($user, now(), '100');

    $history = app(EquityHistory::class)->forUser($user, 30);

    expect($history['points'])->toHaveCount(1)
        ->and($history['metrics'])->toBeNull()
        ->and($history['has_history'])->toBeTrue()
        ->and($history['collecting'])->toBeTrue();
});

it('reports no history for an empty range', function () {
    $user = User::factory()->create();

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['points'])->toBe([])
        ->and($history['metrics'])->toBeNull()
        ->and($history['has_history'])->toBeFalse()
        ->and($history['collecting'])->toBeTrue();
});

it('keeps the latest snapshot outside the requested range', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    $latest = historyPoint($user, now()->subDays(10), '50');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history)->toHaveKey('latest')
        ->and($history['points'])->toBe([])
        ->and($history['latest'])->toMatchArray([
            'at' => $latest->captured_at->toIso8601String(),
            'equity' => '50.0000000000000000',
        ]);
});

it('reports no latest snapshot when the user has none', function () {
    $user = User::factory()->create();

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history)->toHaveKey('latest')
        ->and($history['latest'])->toBeNull();
});

it('never exposes another owner as the latest snapshot', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    $other = User::factory()->create();
    $mine = historyPoint($user, now()->subDay(), '100');

    historyPoint($other, now(), '999999');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history)->toHaveKey('latest')
        ->and($history['latest'])->toMatchArray([
            'at' => $mine->captured_at->toIso8601String(),
            'equity' => '100.0000000000000000',
        ]);
});

it('never includes another owner snapshots', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    $other = User::factory()->create();

    historyPoint($user, now()->subDay(), '100');
    historyPoint($user, now(), '110');
    historyPoint($other, now(), '999999');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['points'])->toHaveCount(2)
        ->and(array_column($history['points'], 'equity'))->not->toContain('999999.0000000000000000');
});

it('omits return when the start equity is not positive', function () {
    $this->travelTo(Carbon::parse('2026-11-22 12:00:00'));

    $user = User::factory()->create();
    historyPoint($user, now()->subDay(), '0');
    historyPoint($user, now(), '10');

    $history = app(EquityHistory::class)->forUser($user, 7);

    expect($history['metrics']['period_return'])->toBeNull()
        ->and($history['metrics']['peak_equity'])->toBe('10.0000000000000000')
        ->and($history['metrics']['max_drawdown'])->toBe('0.00');
});
