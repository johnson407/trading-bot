<?php

namespace App\Domain\Analytics;

use App\Domain\Portfolio\MarkPrice;
use App\Domain\Support\Decimal;
use App\Domain\Support\Symbol;
use App\Models\EquitySnapshot;
use App\Models\User;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Log;
use InvalidArgumentException;
use Throwable;

/**
 * Captures one account-level equity row per user, interval bucket, and quote
 * asset.
 *
 * The snapshot is intentionally outside the bot tick path: a slow or failing
 * capture must never delay or roll back trading work. Each user is isolated so
 * one bad account cannot prevent the rest from being captured.
 */
class EquitySnapshotter
{
    public function capture(): int
    {
        $captured = 0;
        $capturedAt = $this->bucketStart();

        User::query()
            ->whereHas('bots', fn ($query) => $query->withTrashed())
            ->with(['bots' => fn ($query) => $query->withTrashed()])
            ->each(function (User $user) use (&$captured, $capturedAt): void {
                try {
                    $this->snapshotUser($user, $capturedAt);
                    $captured++;
                } catch (Throwable $exception) {
                    Log::error('Failed to capture equity snapshot.', [
                        'user_id' => $user->id,
                        'error' => $exception->getMessage(),
                    ]);
                }
            });

        return $captured;
    }

    protected function snapshotUser(User $user, CarbonImmutable $capturedAt): void
    {
        if ($user->bots->isEmpty()) {
            return;
        }

        /** @var array<string, array{quote_value: Decimal, base_value: Decimal, realized_pnl: Decimal, unrealized_pnl: Decimal, fees_paid: Decimal, bot_count: int}> $groups */
        $groups = [];

        foreach ($user->bots as $bot) {
            try {
                $quoteAsset = Symbol::quote((string) $bot->symbol);
            } catch (InvalidArgumentException $exception) {
                Log::warning('Skipping equity snapshot for a bot with an invalid symbol.', [
                    'user_id' => $user->id,
                    'bot_id' => $bot->id,
                    'symbol' => $bot->symbol,
                    'error' => $exception->getMessage(),
                ]);

                continue;
            }

            $groups[$quoteAsset] ??= [
                'quote_value' => Decimal::zero(),
                'base_value' => Decimal::zero(),
                'realized_pnl' => Decimal::zero(),
                'unrealized_pnl' => Decimal::zero(),
                'fees_paid' => Decimal::zero(),
                'bot_count' => 0,
            ];

            $quote = Decimal::of($bot->quote_inventory);
            $base = Decimal::of($bot->base_inventory);
            $mark = MarkPrice::for($bot);

            $botBaseValue = $mark === null ? Decimal::zero() : $base->mul($mark);

            $groups[$quoteAsset]['quote_value'] = $groups[$quoteAsset]['quote_value']->add($quote);
            $groups[$quoteAsset]['base_value'] = $groups[$quoteAsset]['base_value']->add($botBaseValue);
            $groups[$quoteAsset]['realized_pnl'] = $groups[$quoteAsset]['realized_pnl']->add(Decimal::of($bot->realized_pnl));
            $groups[$quoteAsset]['fees_paid'] = $groups[$quoteAsset]['fees_paid']->add(Decimal::of($bot->fees_paid));
            $groups[$quoteAsset]['bot_count']++;

            if ($base->isPositive() && $mark !== null) {
                $groups[$quoteAsset]['unrealized_pnl'] = $groups[$quoteAsset]['unrealized_pnl']->add(
                    $mark->sub(Decimal::of($bot->average_entry_price))->mul($base)
                );
            }
        }

        if ($groups === []) {
            return;
        }

        ksort($groups);

        $rows = [];
        $now = now();

        foreach ($groups as $quoteAsset => $values) {
            $rows[] = [
                'user_id' => $user->id,
                'captured_at' => $capturedAt,
                'quote_asset' => $quoteAsset,
                'equity' => $values['quote_value']->add($values['base_value'])->toString(),
                'quote_value' => $values['quote_value']->toString(),
                'base_value' => $values['base_value']->toString(),
                'realized_pnl' => $values['realized_pnl']->toString(),
                'unrealized_pnl' => $values['unrealized_pnl']->toString(),
                'fees_paid' => $values['fees_paid']->toString(),
                'bot_count' => $values['bot_count'],
                'created_at' => $now,
                'updated_at' => $now,
            ];
        }

        EquitySnapshot::query()->upsert(
            $rows,
            ['user_id', 'captured_at', 'quote_asset'],
            [
                'equity',
                'quote_value',
                'base_value',
                'realized_pnl',
                'unrealized_pnl',
                'fees_paid',
                'bot_count',
                'updated_at',
            ],
        );
    }

    protected function bucketStart(): CarbonImmutable
    {
        $intervalMinutes = max(1, (int) config('analytics.capture_interval_minutes', 5));
        $intervalSeconds = $intervalMinutes * 60;
        $bucket = intdiv(now()->getTimestamp(), $intervalSeconds) * $intervalSeconds;

        return CarbonImmutable::createFromTimestampUTC($bucket);
    }
}
