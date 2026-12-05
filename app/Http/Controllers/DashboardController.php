<?php

namespace App\Http\Controllers;

use App\Domain\Analytics\EquityHistory;
use App\Domain\Bot\BotHealth;
use App\Domain\Portfolio\InventoryLedger;
use App\Domain\Portfolio\MarkPrice;
use App\Domain\Support\Decimal;
use App\Domain\Support\Symbol;
use App\Models\ActivityLog;
use App\Models\Bot;
use App\Services\Engine\EngineHeartbeat;
use Illuminate\Database\Eloquent\Collection;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Log;
use Inertia\Inertia;
use Inertia\Response;
use InvalidArgumentException;

class DashboardController extends Controller
{
    public function __invoke(Request $request, InventoryLedger $ledger, EquityHistory $history, EngineHeartbeat $heartbeat, BotHealth $botHealth): Response
    {
        $user = $request->user();

        /** @var Collection<int, Bot> $bots */
        $bots = Bot::withTrashed()->where('user_id', $user->id)->get();

        $counts = [
            'total' => 0,
            'running' => 0,
            'paused' => 0,
            'idle' => 0,
            'stopped' => 0,
        ];

        /** @var array<string, array{realized: Decimal, unrealized: Decimal}> $pnlByQuote */
        $pnlByQuote = [];

        foreach ($bots as $bot) {
            if (! $bot->trashed()) {
                $status = $bot->status->value;
                $counts['total']++;
                $counts[$status] = ($counts[$status] ?? 0) + 1;
            }

            try {
                $quoteAsset = Symbol::quote((string) $bot->symbol);
            } catch (InvalidArgumentException $exception) {
                Log::warning('Skipping dashboard P&L for a bot with an invalid symbol.', [
                    'user_id' => $user->id,
                    'bot_id' => $bot->id,
                    'symbol' => $bot->symbol,
                    'error' => $exception->getMessage(),
                ]);

                continue;
            }

            $pnlByQuote[$quoteAsset] ??= [
                'realized' => Decimal::zero(),
                'unrealized' => Decimal::zero(),
            ];

            $pnlByQuote[$quoteAsset]['realized'] = $pnlByQuote[$quoteAsset]['realized']->add($bot->realized_pnl);

            $mark = MarkPrice::for($bot);

            if ($mark !== null) {
                $pnlByQuote[$quoteAsset]['unrealized'] = $pnlByQuote[$quoteAsset]['unrealized']->add($ledger->unrealizedPnl($bot, $mark));
            }
        }

        ksort($pnlByQuote);

        $pnlPayload = [];
        $singlePnl = count($pnlByQuote) === 1 ? reset($pnlByQuote) : null;
        $empty = $pnlByQuote === [];

        foreach ($pnlByQuote as $quoteAsset => $values) {
            $pnlPayload[] = [
                'quote_asset' => $quoteAsset,
                'realized_pnl' => $values['realized']->toString(),
                'unrealized_pnl' => $values['unrealized']->toString(),
            ];
        }

        $activity = ActivityLog::query()
            ->where('user_id', $user->id)
            ->with('bot:id,name,deleted_at')
            ->orderByDesc('id')
            ->limit(10)
            ->get()
            ->map(fn (ActivityLog $log) => [
                'id' => $log->id,
                'type' => $log->type,
                'severity' => $log->severity,
                'message' => $log->message,
                'bot' => $log->bot?->name,
                'bot_id' => $log->bot_id,
                'archived' => $log->bot?->trashed() ?? false,
                'created_at' => $log->created_at?->toIso8601String(),
            ])
            ->all();

        $ranges = array_map('intval', (array) config('analytics.ranges', [7, 30, 90]));
        $defaultRange = (int) config('analytics.default_range_days', 30);
        $requestedRange = $request->query('range');
        $requestedRange = is_numeric($requestedRange) ? (int) $requestedRange : null;
        $rangeDays = in_array($requestedRange, $ranges, true) ? $requestedRange : $defaultRange;
        $engine = $heartbeat->status();

        return Inertia::render('Dashboard', [
            'summary' => [
                ...$counts,
                'realized_pnl' => $singlePnl === null ? ($empty ? '0' : null) : $singlePnl['realized']->toString(),
                'unrealized_pnl' => $singlePnl === null ? ($empty ? '0' : null) : $singlePnl['unrealized']->toString(),
            ],
            'pnl_by_quote' => $pnlPayload,
            'recentActivity' => $activity,
            'equityHistory' => fn () => $history->forUser($user, $rangeDays),
            'botHealth' => $botHealth->forBots($bots, $engine),
            'engine' => $engine,
        ]);
    }
}
