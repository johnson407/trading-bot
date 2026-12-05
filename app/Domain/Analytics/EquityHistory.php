<?php

namespace App\Domain\Analytics;

use App\Domain\Support\Decimal;
use App\Models\EquitySnapshot;
use App\Models\User;
use Illuminate\Support\Collection;

class EquityHistory
{
    /**
     * @return array{
     *     series: array<int, array{
     *         quote_asset: string,
     *         points: array<int, array{at: string, equity: string}>,
     *         metrics: array{period_return: ?string, peak_equity: string, max_drawdown: string}|null,
     *         latest: array{at: string, equity: string}|null,
     *         collecting: bool,
     *         has_history: bool
     *     }>,
     *     points: array<int, array{at: string, equity: string}>,
     *     metrics: array{period_return: ?string, peak_equity: string, max_drawdown: string}|null,
     *     latest: array{at: string, equity: string}|null,
     *     range_days: int,
     *     available_ranges: array<int, int>,
     *     has_history: bool,
     *     collecting: bool,
     *     legacy_count: int
     * }
     */
    public function forUser(User $user, int $days): array
    {
        $days = max(1, $days);
        $rangeStart = now('UTC')->subDays($days);

        $snapshots = $user->equitySnapshots()
            ->whereNotNull('quote_asset')
            ->where('captured_at', '>=', $rangeStart)
            ->orderBy('captured_at')
            ->get(['captured_at', 'equity', 'quote_asset']);

        $legacyCount = $user->equitySnapshots()
            ->whereNull('quote_asset')
            ->where('captured_at', '>=', $rangeStart)
            ->count();

        $grouped = $snapshots->groupBy('quote_asset');

        $latestRows = $user->equitySnapshots()
            ->whereNotNull('quote_asset')
            ->orderByDesc('captured_at')
            ->get(['captured_at', 'equity', 'quote_asset'])
            ->unique('quote_asset')
            ->keyBy('quote_asset');

        /** @var Collection<int, string> $quoteAssets */
        $quoteAssets = $grouped->keys()
            ->merge($latestRows->keys())
            ->unique()
            ->sort()
            ->values();

        $series = [];

        foreach ($quoteAssets as $quoteAsset) {
            /** @var Collection<int, EquitySnapshot> $rows */
            $rows = $grouped->get($quoteAsset, collect())->values();
            $points = $rows
                ->map(fn (EquitySnapshot $snapshot): array => [
                    'at' => $snapshot->captured_at->toIso8601String(),
                    'equity' => $snapshot->equity,
                ])
                ->all();
            $latest = $latestRows->get($quoteAsset);

            $series[] = [
                'quote_asset' => $quoteAsset,
                'points' => $this->downsample($points),
                'metrics' => $this->metrics($rows->all()),
                'latest' => $latest === null ? null : [
                    'at' => $latest->captured_at->toIso8601String(),
                    'equity' => $latest->equity,
                ],
                'collecting' => count($points) < 2,
                'has_history' => $points !== [],
            ];
        }

        $single = count($series) === 1 ? $series[0] : null;

        return [
            'series' => $series,
            'points' => $single['points'] ?? [],
            'metrics' => $single['metrics'] ?? null,
            'latest' => $single['latest'] ?? null,
            'range_days' => $days,
            'available_ranges' => array_map('intval', config('analytics.ranges', [7, 30, 90])),
            'has_history' => $single ? $single['has_history'] : $this->anyHistory($series),
            'collecting' => $single ? $single['collecting'] : $this->allCollecting($series),
            'legacy_count' => $legacyCount,
        ];
    }

    /**
     * @param  array<int, array{has_history: bool}>  $series
     */
    private function anyHistory(array $series): bool
    {
        foreach ($series as $entry) {
            if ($entry['has_history']) {
                return true;
            }
        }

        return false;
    }

    /**
     * @param  array<int, array{collecting: bool}>  $series
     */
    private function allCollecting(array $series): bool
    {
        foreach ($series as $entry) {
            if (! $entry['collecting']) {
                return false;
            }
        }

        return true;
    }

    /**
     * @param  array<int, array{at: string, equity: string}>  $points
     * @return array<int, array{at: string, equity: string}>
     */
    private function downsample(array $points): array
    {
        $count = count($points);
        $cap = max(2, (int) config('analytics.chart_points', 500));

        if ($count <= $cap) {
            return $points;
        }

        $step = ($count - 1) / ($cap - 1);
        $sampled = [];

        for ($index = 0; $index < $cap; $index++) {
            $sampled[] = $points[(int) round($index * $step)];
        }

        return $sampled;
    }

    /**
     * @param  array<int, EquitySnapshot>  $snapshots
     * @return array{period_return: ?string, peak_equity: string, max_drawdown: string}|null
     */
    private function metrics(array $snapshots): ?array
    {
        if (count($snapshots) < 2) {
            return null;
        }

        $start = Decimal::of($snapshots[0]->equity);
        $end = Decimal::of($snapshots[array_key_last($snapshots)]->equity);
        $periodReturn = $start->isPositive()
            ? $end->sub($start)->div($start)->mul('100')->round(2)->toFixed(2)
            : null;

        $peak = Decimal::of($snapshots[0]->equity);
        $peakEquity = $snapshots[0]->equity;
        $maxDrawdown = Decimal::zero();

        foreach ($snapshots as $snapshot) {
            $equity = Decimal::of($snapshot->equity);

            if ($equity->greaterThan($peak)) {
                $peak = $equity;
                $peakEquity = $snapshot->equity;
            }

            if (! $peak->isPositive()) {
                continue;
            }

            $drawdown = $peak->sub($equity)->div($peak)->mul('100');

            if ($drawdown->greaterThan($maxDrawdown)) {
                $maxDrawdown = $drawdown;
            }
        }

        return [
            'period_return' => $periodReturn,
            'peak_equity' => $peakEquity,
            'max_drawdown' => $maxDrawdown->round(2)->toFixed(2),
        ];
    }
}
