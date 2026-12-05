<?php

use App\Domain\Support\Symbol;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    /**
     * Normalize and backfill sweep symbols alongside bots and backtest runs.
     * Sweeps store the symbol directly, so a malformed row cannot be repaired
     * from a config snapshot and must fail deployment explicitly.
     */
    public function up(): void
    {
        $invalid = [];

        DB::table('backtest_sweeps')->orderBy('id')->chunkById(100, function ($sweeps) use (&$invalid): void {
            foreach ($sweeps as $sweep) {
                $symbol = trim((string) $sweep->symbol);

                if (! Symbol::isValid($symbol) && $sweep->bot_id !== null) {
                    $symbol = (string) DB::table('bots')
                        ->where('id', $sweep->bot_id)
                        ->value('symbol');
                }

                if (! Symbol::isValid($symbol)) {
                    $symbol = (string) DB::table('backtest_runs')
                        ->where('sweep_id', $sweep->id)
                        ->orderBy('id')
                        ->value('symbol');
                }

                if (! Symbol::isValid($symbol)) {
                    $invalid[] = 'backtest_sweeps#'.$sweep->id;

                    continue;
                }

                $normalized = strtoupper(trim($symbol));

                if ($normalized !== $sweep->symbol) {
                    DB::table('backtest_sweeps')->where('id', $sweep->id)->update(['symbol' => $normalized]);
                }
            }
        });

        if ($invalid !== []) {
            throw new RuntimeException(
                'Cannot normalize sweep symbols; repair these rows before deploying: '.implode(', ', $invalid),
            );
        }
    }

    public function down(): void
    {
        // Forward-only: normalized and backfilled symbols are not reverted.
    }
};
