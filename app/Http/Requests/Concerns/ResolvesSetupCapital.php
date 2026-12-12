<?php

namespace App\Http\Requests\Concerns;

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Domain\Grid\PresetResolver;
use App\Domain\Grid\SetupCapital;
use App\Domain\Grid\SetupCapitalPlan;

trait ResolvesSetupCapital
{
    public function isSourceBacked(): bool
    {
        return $this->filled('source_backtest_run_id');
    }

    public function setupCapitalPlan(?MarketData $market = null): SetupCapitalPlan
    {
        $presetKey = $this->filled('preset_key') ? (string) $this->input('preset_key') : null;
        $presetUtilization = null;

        if ($presetKey !== null) {
            $preset = app(PresetResolver::class)->find($presetKey);
            $presetUtilization = isset($preset['utilization']) ? (string) $preset['utilization'] : null;
        }

        return app(SetupCapital::class)->plan(
            symbol: (string) $this->input('symbol'),
            market: $market,
            centerPrice: (string) $this->input('center_price'),
            levelsPerSide: (int) $this->input('level_count'),
            orderQuantity: (string) $this->input('order_quantity'),
            quick: $presetKey !== null,
            presetUtilization: $presetUtilization,
        );
    }
}
