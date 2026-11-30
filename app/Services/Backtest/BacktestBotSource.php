<?php

namespace App\Services\Backtest;

use App\Domain\Backtest\Enums\BacktestStatus;
use App\Domain\Strategy\StrategyRegistry;
use App\Models\BacktestRun;
use App\Models\User;
use Illuminate\Database\Eloquent\ModelNotFoundException;

class BacktestBotSource
{
    public function __construct(
        private readonly BacktestBotPrefill $prefill,
        private readonly StrategyRegistry $strategies,
    ) {}

    /**
     * Resolve a source run scoped to its owner.
     *
     * @throws ModelNotFoundException
     */
    public function find(User $user, int $runId): BacktestRun
    {
        return BacktestRun::query()
            ->where('user_id', $user->id)
            ->findOrFail($runId);
    }

    public function evaluate(
        BacktestRun $run,
        ?User $user,
        bool $withValues = true,
    ): BacktestBotSourceResult {
        $reason = match (true) {
            $user === null => BacktestBotSourceReason::Guest,
            $run->user_id !== $user->id => BacktestBotSourceReason::NotOwner,
            $run->status !== BacktestStatus::Completed => BacktestBotSourceReason::NotCompleted,
            ! $this->prefill->supports($run->config_snapshot) => BacktestBotSourceReason::UnsupportedSnapshot,
            default => BacktestBotSourceReason::None,
        };

        $usable = $reason === BacktestBotSourceReason::None;

        return new BacktestBotSourceResult(
            usable: $usable,
            reason: $reason,
            values: $usable && $withValues ? $this->prefill->fromRun($run) : null,
            exchangeAllowed: $this->exchangeAllowed($run),
        );
    }

    public function canCreate(BacktestRun $run, ?User $user): bool
    {
        $result = $this->evaluate($run, $user, withValues: false);
        $strategyKey = $run->strategy_key;

        return $result->usable
            && $result->exchangeAllowed
            && is_string($strategyKey)
            && $this->strategies->has($strategyKey);
    }

    private function exchangeAllowed(BacktestRun $run): bool
    {
        $snapshotBot = $run->config_snapshot['bot'] ?? null;
        $exchange = is_array($snapshotBot) ? ($snapshotBot['exchange'] ?? null) : null;

        return is_string($exchange)
            && in_array($exchange, (array) config('trading.exchanges', []), true);
    }
}
