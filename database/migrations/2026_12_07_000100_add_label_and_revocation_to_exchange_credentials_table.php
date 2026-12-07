<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('exchange_credentials', function (Blueprint $table) {
            $table->dropUnique(['user_id', 'exchange']);
            $table->string('label', 64)->nullable()->after('exchange');
            $table->timestamp('revoked_at')->nullable()->after('testnet');
        });

        DB::statement(<<<'SQL'
            WITH base AS (
                SELECT id,
                       user_id,
                       left(initcap(exchange), 48) || ' ' ||
                           CASE WHEN testnet THEN 'testnet' ELSE 'real' END AS base_label,
                       row_number() OVER (
                           PARTITION BY user_id, lower(left(initcap(exchange), 48) || ' ' ||
                               CASE WHEN testnet THEN 'testnet' ELSE 'real' END)
                           ORDER BY id
                       ) AS duplicate_rank
                FROM exchange_credentials
            )
            UPDATE exchange_credentials AS credentials
            SET label = CASE
                WHEN base.duplicate_rank = 1 THEN base.base_label
                ELSE base.base_label || ' #' || credentials.id
            END
            FROM base
            WHERE credentials.id = base.id
        SQL);

        DB::statement('ALTER TABLE exchange_credentials ALTER COLUMN label SET NOT NULL');

        Schema::table('exchange_credentials', function (Blueprint $table) {
            $table->unique(['user_id', 'label']);
            $table->index(['user_id', 'exchange']);
            $table->index('revoked_at');
        });

        Schema::table('bots', function (Blueprint $table) {
            $table->index('exchange_credential_id');
        });
    }

    public function down(): void
    {
        Schema::table('bots', function (Blueprint $table) {
            $table->dropIndex(['exchange_credential_id']);
        });

        Schema::table('exchange_credentials', function (Blueprint $table) {
            $table->dropUnique(['user_id', 'label']);
            $table->dropIndex(['user_id', 'exchange']);
            $table->dropIndex(['revoked_at']);
            $table->dropColumn(['label', 'revoked_at']);
        });

        Schema::table('exchange_credentials', function (Blueprint $table) {
            $table->unique(['user_id', 'exchange']);
        });
    }
};
