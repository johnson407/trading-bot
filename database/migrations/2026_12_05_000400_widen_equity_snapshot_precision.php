<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    /**
     * Widen equity snapshots to the same 16-decimal storage precision as bot
     * balances. The previous 8 decimals could round a small crypto-quoted
     * equity or fee value to zero.
     */
    public function up(): void
    {
        Schema::table('equity_snapshots', function (Blueprint $table) {
            $table->decimal('equity', 32, 16)->change();
            $table->decimal('quote_value', 32, 16)->change();
            $table->decimal('base_value', 32, 16)->change();
            $table->decimal('realized_pnl', 32, 16)->change();
            $table->decimal('unrealized_pnl', 32, 16)->change();
            $table->decimal('fees_paid', 32, 16)->change();
        });
    }

    public function down(): void
    {
        // Forward-only: narrowing back to 8 decimals would silently lose data.
    }
};
