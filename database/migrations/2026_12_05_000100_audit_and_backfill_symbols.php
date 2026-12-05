<?php

use App\Domain\Support\Symbol;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    /**
     * Normalize stored symbols and backfill missing values before the runtime
     * starts rejecting empty or malformed symbols. Any row that cannot be
     * repaired is reported explicitly so deployment stops instead of running
     * with an invented pair.
     */
    public function up(): void
    {
        $invalid = [];

        DB::table('bots')->orderBy('id')->chunkById(100, function ($bots) use (&$invalid): void {
            foreach ($bots as $bot) {
                $symbol = trim((string) $bot->symbol);

                if (! Symbol::isValid($symbol) && $bot->source_backtest_run_id !== null) {
                    $symbol = (string) DB::table('backtest_runs')
                        ->where('id', $bot->source_backtest_run_id)
                        ->value('symbol');
                }

                if (! Symbol::isValid($symbol)) {
                    $invalid[] = 'bots#'.$bot->id;

                    continue;
                }

                $normalized = strtoupper(trim($symbol));

                if ($normalized !== $bot->symbol) {
                    DB::table('bots')->where('id', $bot->id)->update(['symbol' => $normalized]);
                }
            }
        });

        DB::table('backtest_runs')->orderBy('id')->chunkById(100, function ($runs) use (&$invalid): void {
            foreach ($runs as $run) {
                $symbol = trim((string) $run->symbol);

                if (! Symbol::isValid($symbol) && $run->bot_id !== null) {
                    $symbol = (string) DB::table('bots')->where('id', $run->bot_id)->value('symbol');
                }

                if (! Symbol::isValid($symbol)) {
                    $invalid[] = 'backtest_runs#'.$run->id;

                    continue;
                }

                $normalized = strtoupper(trim($symbol));
                $snapshot = is_string($run->config_snapshot)
                    ? json_decode($run->config_snapshot, true)
                    : $run->config_snapshot;
                $configSnapshot = $run->config_snapshot;

                if (is_array($snapshot) && isset($snapshot['bot']) && is_array($snapshot['bot'])) {
                    $snapshot['bot']['symbol'] = $normalized;
                    $configSnapshot = json_encode($snapshot, JSON_UNESCAPED_SLASHES);
                }

                DB::table('backtest_runs')->where('id', $run->id)->update([
                    'symbol' => $normalized,
                    'config_snapshot' => $configSnapshot,
                ]);
            }
        });

        if ($invalid !== []) {
            throw new RuntimeException(
                'Cannot normalize symbols; repair these rows before deploying: '.implode(', ', $invalid),
            );
        }
    }

    public function down(): void
    {
        // Forward-only: normalized and backfilled symbols are not reverted.
    }
};
