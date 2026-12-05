<?php

use App\Models\BacktestRun;
use App\Models\BacktestSweep;
use App\Models\Bot;
use Illuminate\Foundation\Testing\RefreshDatabase;

uses(RefreshDatabase::class);

function runSymbolAuditMigration(): void
{
    $migration = require database_path('migrations/2026_12_05_000100_audit_and_backfill_symbols.php');
    $migration->up();
}

function runSweepSymbolAuditMigration(): void
{
    $migration = require database_path('migrations/2026_12_05_000300_audit_and_normalize_sweep_symbols.php');
    $migration->up();
}

it('fails the audit when a bot symbol cannot be recovered', function () {
    $bot = Bot::factory()->create([
        'symbol' => '',
        'source_backtest_run_id' => null,
    ]);

    expect(fn () => runSymbolAuditMigration())
        ->toThrow(RuntimeException::class, "bots#{$bot->id}");
});

it('backfills a bot symbol from its source backtest run', function () {
    $run = BacktestRun::factory()->create(['symbol' => 'bnb/btc']);
    $bot = Bot::factory()->create([
        'symbol' => '',
        'source_backtest_run_id' => $run->id,
    ]);

    runSymbolAuditMigration();

    expect($bot->fresh()->symbol)->toBe('BNB/BTC')
        ->and($run->fresh()->symbol)->toBe('BNB/BTC')
        ->and($run->fresh()->config_snapshot['bot']['symbol'])->toBe('BNB/BTC');
});

it('backfills a backtest run symbol from its bot', function () {
    $bot = Bot::factory()->create(['symbol' => 'bnb/btc']);
    $run = BacktestRun::factory()->create([
        'bot_id' => $bot->id,
        'symbol' => '',
    ]);

    runSymbolAuditMigration();

    expect($run->fresh()->symbol)->toBe('BNB/BTC')
        ->and($run->fresh()->config_snapshot['bot']['symbol'])->toBe('BNB/BTC');
});

it('backfills and normalizes a sweep symbol from its bot', function () {
    $bot = Bot::factory()->create(['symbol' => 'bnb/btc']);
    $sweep = BacktestSweep::factory()->forBot($bot)->create(['symbol' => '']);

    runSweepSymbolAuditMigration();

    expect($sweep->fresh()->symbol)->toBe('BNB/BTC');
});

it('backfills a sweep symbol from one of its runs', function () {
    $sweep = BacktestSweep::factory()->create(['symbol' => '']);
    BacktestRun::factory()->create([
        'sweep_id' => $sweep->id,
        'symbol' => 'bnb/btc',
    ]);

    runSweepSymbolAuditMigration();

    expect($sweep->fresh()->symbol)->toBe('BNB/BTC');
});

it('fails the sweep audit when a symbol cannot be recovered', function () {
    $sweep = BacktestSweep::factory()->create(['symbol' => '', 'bot_id' => null]);

    expect(fn () => runSweepSymbolAuditMigration())
        ->toThrow(RuntimeException::class, "backtest_sweeps#{$sweep->id}");
});
