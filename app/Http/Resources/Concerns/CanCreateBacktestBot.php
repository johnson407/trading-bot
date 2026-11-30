<?php

namespace App\Http\Resources\Concerns;

use App\Models\BacktestRun;
use App\Services\Backtest\BacktestBotSource;
use Illuminate\Http\Request;

trait CanCreateBacktestBot
{
    private function canCreateBot(Request $request): bool
    {
        $run = $this->resource;

        if (! $run instanceof BacktestRun) {
            return false;
        }

        return app(BacktestBotSource::class)->canCreate($run, $request->user());
    }
}
