<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('equity_snapshots', function (Blueprint $table) {
            $table->string('quote_asset', 12)->nullable()->after('captured_at');
            $table->dropUnique(['user_id', 'captured_at']);
            $table->unique(['user_id', 'captured_at', 'quote_asset']);
            $table->index('quote_asset');
        });

        DB::statement(
            'CREATE UNIQUE INDEX equity_snapshots_user_captured_legacy_unique
             ON equity_snapshots (user_id, captured_at)
             WHERE quote_asset IS NULL'
        );
    }

    public function down(): void
    {
        DB::statement('DROP INDEX IF EXISTS equity_snapshots_user_captured_legacy_unique');

        Schema::table('equity_snapshots', function (Blueprint $table) {
            $table->dropUnique(['user_id', 'captured_at', 'quote_asset']);
            $table->dropIndex(['quote_asset']);
            $table->dropColumn('quote_asset');
            $table->unique(['user_id', 'captured_at']);
        });
    }
};
