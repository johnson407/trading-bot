<?php

namespace App\Http\Controllers;

use App\Actions\CreateBacktestRun;
use App\Actions\CreateBacktestRunOutcome;
use App\Domain\Backtest\Enums\BacktestStatus;
use App\Domain\Backtest\Enums\Timeframe;
use App\Domain\Support\Decimal;
use App\Domain\Support\Symbol;
use App\Http\Requests\StoreBacktestRequest;
use App\Http\Resources\BacktestFillResource;
use App\Http\Resources\BacktestRunResource;
use App\Models\BacktestRun;
use App\Models\User;
use App\Services\Exchange\MarketDataResolver;
use DateTimeImmutable;
use DateTimeZone;
use Illuminate\Foundation\Auth\Access\AuthorizesRequests;
use Illuminate\Http\RedirectResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Arr;
use Illuminate\Support\Collection;
use Inertia\Inertia;
use Inertia\Response;

class BacktestController extends Controller
{
    use AuthorizesRequests;

    public function index(Request $request, MarketDataResolver $markets): Response
    {
        $runs = $request->user()->backtestRuns()
            ->latest('created_at')
            ->limit(100)
            ->get();

        foreach ($runs as $run) {
            $this->applyMarketPrecision($run, $markets);
        }

        return Inertia::render('Backtests/Index', [
            'runs' => collect(BacktestRunResource::collection($runs)->resolve())
                ->map(fn (array $run) => Arr::except($run, [
                    'config_snapshot',
                    'equity_curve',
                ]))
                ->values(),
            'active' => $runs->contains(fn (BacktestRun $run) => $run->isActive()),
        ]);
    }

    public function create(Request $request, MarketDataResolver $markets): Response
    {
        $bots = $request->user()->bots()
            ->with('strategyConfig')
            ->orderBy('name')
            ->get()
            ->map(function ($bot) use ($markets): array {
                $market = $markets->cached($bot->exchange, $bot->symbol);

                return [
                    'id' => $bot->id,
                    'name' => $bot->name,
                    'exchange' => $bot->exchange,
                    'symbol' => $bot->symbol,
                    'quote_asset' => Symbol::quote($bot->symbol),
                    'price_precision' => $market?->pricePrecision,
                    'amount_precision' => $market?->amountPrecision,
                    'strategy_key' => $bot->strategy_key,
                    'capital_allocation' => $bot->capital_allocation,
                    'fee_rate' => $bot->fee_rate,
                    'has_configuration' => $bot->strategyConfig !== null,
                ];
            })
            ->values();

        $days = max(1, (int) config('backtest.default_days', 30));

        return Inertia::render('Backtests/Create', [
            'bots' => $bots,
            'timeframes' => Timeframe::configured(),
            'defaults' => [
                'timeframe' => (string) config('backtest.default_timeframe', '15m'),
                'start_at' => now('UTC')->subDays($days)->format('Y-m-d'),
                'end_at' => now('UTC')->format('Y-m-d'),
            ],
            'presets' => [
                ['label' => '7 days', 'days' => 7],
                ['label' => '30 days', 'days' => 30],
                ['label' => '90 days', 'days' => 90],
            ],
            'maxCandles' => (int) config('backtest.max_candles', 200_000),
        ]);
    }

    public function store(
        StoreBacktestRequest $request,
        CreateBacktestRun $createBacktestRun,
    ): RedirectResponse {
        $user = $request->user();
        abort_unless($user instanceof User, 403);

        $bot = $user->bots()->find($request->integer('bot_id'));

        abort_if($bot === null, 403);

        $this->authorize('view', $bot);

        $name = $request->validated('name');

        $result = $createBacktestRun->handle(
            $user,
            $bot,
            Timeframe::fromConfig((string) $request->validated('timeframe')),
            $this->utc((string) $request->validated('start_at')),
            $this->utc((string) $request->validated('end_at')),
            is_string($name) ? $name : null,
        );

        return match ($result->outcome) {
            CreateBacktestRunOutcome::PublishFailed => redirect()
                ->route('backtests.show', $result->run)
                ->withErrors(['backtest' => CreateBacktestRun::PUBLISH_FAILED_MESSAGE]),
            CreateBacktestRunOutcome::Queued => redirect()
                ->route('backtests.show', $result->run)
                ->with('status', 'Backtest queued. Results will appear as the replay progresses.'),
        };
    }

    public function show(BacktestRun $run, MarketDataResolver $markets): Response
    {
        $this->authorize('view', $run);

        $this->applyMarketPrecision($run, $markets);
        $run->load(['fills' => fn ($query) => $query->orderBy('sequence')->limit(500)]);

        $compareIds = collect();

        if ($run->status === BacktestStatus::Completed) {
            $candidates = BacktestRun::query()
                ->where('user_id', $run->user_id)
                ->whereKeyNot($run->id)
                ->where('status', BacktestStatus::Completed->value)
                ->where('symbol', $run->symbol)
                ->where('timeframe', $run->timeframe)
                ->where('start_at', $run->start_at)
                ->where('end_at', $run->end_at)
                ->latest()
                ->limit(3)
                ->get();

            $compareIds = $candidates
                ->pluck('id')
                ->prepend($run->id)
                ->values();
        }

        return Inertia::render('Backtests/Show', [
            'run' => BacktestRunResource::make($run)->resolve(),
            'fills' => BacktestFillResource::collection($run->fills)->resolve(),
            'compareIds' => $compareIds,
            'assumptions' => [
                'Fills happen at the candle close only: a buy limit fills when the close is at or below the limit, a sell when the close is at or above it. The fill price is the limit, in full, with no slippage.',
                'Every run starts flat with quote inventory equal to the bot capital allocation, zero base inventory, and no open orders. Inventory held by the live bot is not carried in.',
                'Buying is bounded by available quote inventory, including fees. Orders placed during a candle are not eligible to fill until the next candle.',
                'Exchange precision and minimum amount/notional rules are not applied in this version. Orders use the strategy values as produced.',
                'Protective exits are evaluated at the candle close only, not intrabar. A trigger cancels simulated orders and ends the run; inventory is not liquidated.',
                'Results are directional, not predictive. A past range is not a promise of future performance. Each close-only fill observes one close per interval, so results depend on the timeframe; compare runs using the same timeframe and range.',
            ],
        ]);
    }

    public function compare(Request $request, MarketDataResolver $markets): Response
    {
        $validated = $request->validate([
            'ids' => ['required', 'array', 'min:2', 'max:4'],
            'ids.*' => ['integer', 'distinct'],
        ]);

        $ids = array_values(array_unique(array_map('intval', $validated['ids'])));

        if (count($ids) < 2) {
            abort(422, 'Select two to four completed runs that you own.');
        }
        $runs = $request->user()->backtestRuns()
            ->whereIn('id', $ids)
            ->where('status', BacktestStatus::Completed->value)
            ->get()
            ->keyBy('id');

        if ($runs->count() !== count($ids)) {
            abort(422, 'Select two to four completed runs that you own.');
        }

        /** @var Collection<int, BacktestRun> $ordered */
        $ordered = collect($ids)->map(fn (int $id) => $runs->get($id))->values();
        $first = $ordered->first();

        foreach ($ordered as $run) {
            if ($run->symbol !== $first->symbol
                || $run->timeframe !== $first->timeframe
                || ! $run->start_at->equalTo($first->start_at)
                || ! $run->end_at->equalTo($first->end_at)) {
                abort(422, 'Selected runs must share the same symbol, timeframe, start, and end.');
            }
        }

        return Inertia::render('Backtests/Compare', [
            'runs' => $ordered->map(function (BacktestRun $run) use ($markets): array {
                $this->applyMarketPrecision($run, $markets);
                $resource = BacktestRunResource::make($run)->resolve();
                $capital = Decimal::of($run->capital_allocation);

                $resource['normalized_curve'] = collect($run->equity_curve ?? [])
                    ->map(fn (array $point) => [
                        'at' => $point['at'] ?? null,
                        'value' => $capital->isZero()
                            ? '0'
                            : Decimal::of((string) ($point['equity'] ?? '0'))->div($capital)->toString(),
                    ])
                    ->values()
                    ->all();

                return $resource;
            })->values(),
        ]);
    }

    public function destroy(BacktestRun $run): RedirectResponse
    {
        $this->authorize('delete', $run);

        $run->delete();

        return redirect()
            ->route('backtests.index')
            ->with('status', 'Backtest deleted.');
    }

    private function applyMarketPrecision(BacktestRun $run, MarketDataResolver $markets): void
    {
        $market = $markets->cached((string) $run->exchange, (string) $run->symbol);

        $run->setAttribute('price_precision', $market?->pricePrecision);
        $run->setAttribute('amount_precision', $market?->amountPrecision);
    }

    private function utc(string $value): DateTimeImmutable
    {
        return (new DateTimeImmutable($value))->setTimezone(new DateTimeZone('UTC'));
    }
}
