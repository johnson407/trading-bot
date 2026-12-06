<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    /**
     * The engine writes grid_off_market when it refuses an off-scale ladder.
     * This constraint must accept the value before that image starts.
     */
    public function up(): void
    {
        DB::statement('ALTER TABLE bots DROP CONSTRAINT IF EXISTS bots_pause_reason_check');

        DB::statement(<<<'SQL'
            ALTER TABLE bots
            ADD CONSTRAINT bots_pause_reason_check
            CHECK (
                pause_reason IS NULL
                OR pause_reason IN (
                    'stale_tick',
                    'risk_limit',
                    'protective_exit',
                    'daily_loss',
                    'kill_switch',
                    'reconciliation_conflict',
                    'tick_failure',
                    'live_gate',
                    'strategy_stop',
                    'unsupported_exchange',
                    'grid_off_market',
                    'user'
                )
            )
            SQL);
    }

    /**
     * Migrations run forward only. Keeping the extra value is harmless to an
     * older engine, which treats it as an ineligible auto-resume cause.
     */
    public function down(): void
    {
        // No-op.
    }
};
