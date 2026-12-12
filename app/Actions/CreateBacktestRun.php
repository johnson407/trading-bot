<?php

namespace App\Actions;

use App\Domain\Backtest\Enums\BacktestStatus;
use App\Domain\Backtest\Enums\Timeframe;
use App\Models\BacktestRun;
use App\Models\Bot;
use App\Models\User;
use App\Services\Backtest\BacktestPeriodValidator;
use App\Services\Backtest\BacktestSnapshotBuilder;
use App\Services\Engine\CommandPublisher;
use DateTimeImmutable;
use Illuminate\Validation\ValidationException;
use InvalidArgumentException;
use Throwable;

class CreateBacktestRun
{
    public const PUBLISH_FAILED_MESSAGE = 'The backtest job could not be queued.';

    public function __construct(
        private readonly BacktestSnapshotBuilder $snapshots,
        private readonly BacktestPeriodValidator $periods,
        private readonly CommandPublisher $commands,
    ) {}

    public function handle(
        User $user,
        Bot $bot,
        Timeframe $timeframe,
        DateTimeImmutable $startAt,
        DateTimeImmutable $endAt,
        ?string $name = null,
    ): CreateBacktestRunResult {
        if ($bot->user_id !== $user->id) {
            throw new InvalidArgumentException('The selected bot does not belong to this user.');
        }

        $periodError = $this->periods->validate($timeframe, $startAt, $endAt);

        if ($periodError !== null) {
            throw ValidationException::withMessages([
                $periodError['field'] => $periodError['message'],
            ]);
        }

        try {
            $snapshot = $this->snapshots->build($bot, $timeframe, $startAt, $endAt);
        } catch (Throwable $exception) {
            throw ValidationException::withMessages([
                'bot_id' => $exception->getMessage(),
            ]);
        }

        $run = BacktestRun::query()->create([
            'user_id' => $user->id,
            'bot_id' => $bot->id,
            'name' => (string) ($name ?: $bot->name.' backtest'),
            'exchange' => $bot->exchange,
            'symbol' => $bot->symbol,
            'strategy_key' => $bot->strategy_key,
            'timeframe' => $timeframe->value,
            'start_at' => $startAt,
            'end_at' => $endAt,
            'capital_allocation' => $bot->capital_allocation,
            'fee_rate' => $bot->fee_rate ?? '0',
            'config_snapshot' => $snapshot,
            'status' => BacktestStatus::Pending,
            'progress' => 0,
        ]);

        try {
            $this->commands->publish('backtest.run', $user->id, $bot->id, [
                'backtest_run_id' => $run->id,
            ]);
        } catch (Throwable) {
            $run->forceFill([
                'status' => BacktestStatus::Failed,
                'error' => self::PUBLISH_FAILED_MESSAGE,
                'finished_at' => now('UTC'),
            ])->save();

            return new CreateBacktestRunResult($run, CreateBacktestRunOutcome::PublishFailed);
        }

        return new CreateBacktestRunResult($run, CreateBacktestRunOutcome::Queued);
    }
}
