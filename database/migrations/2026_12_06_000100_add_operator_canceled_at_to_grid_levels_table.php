<?php

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('grid_levels', function (Blueprint $table) {
            $table->timestamp('operator_canceled_at')->nullable()->after('state');
        });
    }

    public function down(): void
    {
        Schema::table('grid_levels', function (Blueprint $table) {
            $table->dropColumn('operator_canceled_at');
        });
    }
};
