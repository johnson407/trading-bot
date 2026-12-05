<?php

namespace App\Http\Controllers;

use App\Actions\CreateBacktestSweep;
use App\Domain\Backtest\Enums\BacktestStatus;
use App\Domain\Backtest\Enums\Timeframe;
use App\Domain\Support\Symbol;
use App\Http\Requests\StoreBacktestSweepRequest;
use App\Http\Resources\BacktestSweepResource;
use App\Http\Resources\BacktestSweepRunResource;
use App\Models\BacktestSweep;
use App\Models\Bot;
use App\Services\Backtest\BacktestPeriodValidator;
use App\Services\Exchange\MarketDataResolver;
use DateTimeImmutable;
use DateTimeZone;
use Illuminate\Http\RedirectResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidationException;
use Inertia\Inertia;
use Inertia\Response;

class BacktestSweepController extends Controller
{
    public function index(Request $request, MarketDataResolver $markets): Response
    {
        $sweeps = $request->user()->backtestSweeps()
            ->with('bot:id,name,exchange')
            ->withCount($this->runCounts())
            ->latest('created_at')
            ->limit(100)
            ->get();

        foreach ($sweeps as $sweep) {
            $this->applyMarketPrecision($sweep, $markets);
        }

        return Inertia::render('Backtests/Sweeps/Index', [
            'sweeps' => BacktestSweepResource::collection($sweeps)->resolve(),
            'active' => $sweeps->contains(fn ($sweep) => (int) $sweep->active_runs_count > 0),
        ]);
    }

    public function create(Request $request, MarketDataResolver $markets): Response
    {
        $bots = $request->user()->bots()
            ->with('strategyConfig')
            ->whereIn('strategy_key', BacktestSweep::GRID_STRATEGIES)
            ->orderBy('name')
            ->get()
            ->filter(fn ($bot) => $bot->strategyConfig !== null)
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
                    'has_configuration' => true,
                ];
            })
            ->values();

        $days = max(1, (int) config('backtest.default_days', 30));

        return Inertia::render('Backtests/Sweeps/Create', [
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
            'maxCombinations' => BacktestSweep::maximumRuns(),
            'maxCandles' => (int) config('backtest.max_candles', 200_000),
        ]);
    }

    public function show(Request $request, BacktestSweep $sweep, MarketDataResolver $markets): Response
    {
        abort_unless($sweep->user_id === $request->user()->id, 404);

        $sweep->load('bot:id,name,exchange', 'bot.strategyConfig');
        $sweep->loadCount($this->runCounts());
        $this->applyMarketPrecision($sweep, $markets);

        $runs = $sweep->runs()->latest('id')->get();

        foreach ($runs as $run) {
            $run->setAttribute('price_precision', $sweep->getAttribute('price_precision'));
            $run->setAttribute('amount_precision', $sweep->getAttribute('amount_precision'));
        }

        $spacingType = $runs->first()?->config_snapshot['strategy']['configuration']['spacing_type']
            ?? $sweep->bot?->strategyConfig?->configuration['spacing_type']
            ?? 'arithmetic';
        $completedIds = $runs
            ->filter(fn ($run) => $run->status === BacktestStatus::Completed)
            ->take(4)
            ->pluck('id')
            ->values();

        return Inertia::render('Backtests/Sweeps/Show', [
            'sweep' => BacktestSweepResource::make($sweep)->resolve(),
            'runs' => BacktestSweepRunResource::collection($runs)->resolve(),
            'spacingType' => $spacingType,
            'compareUrl' => $completedIds->count() >= 2
                ? route('backtests.compare', ['ids' => $completedIds->all()])
                : null,
            'active' => $runs->contains(fn ($run) => $run->isActive()),
        ]);
    }

    public function store(
        StoreBacktestSweepRequest $request,
        CreateBacktestSweep $createBacktestSweep,
        BacktestPeriodValidator $periods,
    ): RedirectResponse {
        $bot = $request->user()->bots()->find($request->integer('bot_id'));

        if ($bot === null) {
            abort(403);
        }

        $timeframe = Timeframe::fromConfig((string) $request->validated('timeframe'));
        $utc = new DateTimeZone('UTC');
        $startAt = (new DateTimeImmutable((string) $request->validated('start_at')))->setTimezone($utc);
        $endAt = (new DateTimeImmutable((string) $request->validated('end_at')))->setTimezone($utc);

        $periodError = $periods->validate($timeframe, $startAt, $endAt);

        if ($periodError !== null) {
            throw ValidationException::withMessages([
                $periodError['field'] => $periodError['message'],
            ]);
        }

        try {
            $sweep = $createBacktestSweep->handle(
                $request->user(),
                $bot,
                $timeframe,
                $startAt,
                $endAt,
                [
                    'center_prices' => $request->validated('center_prices'),
                    'spacing_values' => $request->validated('spacing_values'),
                    'level_counts' => $request->validated('level_counts'),
                ],
                $request->validated('name'),
            );
        } catch (\InvalidArgumentException $exception) {
            throw ValidationException::withMessages([
                'parameters' => $exception->getMessage(),
            ]);
        } catch (\RuntimeException $exception) {
            throw ValidationException::withMessages([
                'bot_id' => $exception->getMessage(),
            ]);
        }

        if ($sweep->runs()->where('status', BacktestStatus::Failed->value)->exists()) {
            return redirect()
                ->route('backtest-sweeps.show', $sweep)
                ->withErrors(['backtest' => 'The backtest job could not be queued.']);
        }

        return redirect()
            ->route('backtest-sweeps.show', $sweep)
            ->with('status', 'Sweep queued. Each combination is running as a backtest.');
    }

    private function applyMarketPrecision(BacktestSweep $sweep, MarketDataResolver $markets): void
    {
        $bot = $sweep->getRelationValue('bot');
        $exchange = $bot instanceof Bot && $bot->exchange !== null && $bot->exchange !== ''
            ? $bot->exchange
            : (string) config('trading.default_exchange', 'binance');

        $market = $markets->cached($exchange, (string) $sweep->symbol);

        $sweep->setAttribute('price_precision', $market?->pricePrecision);
        $sweep->setAttribute('amount_precision', $market?->amountPrecision);
    }

    /** @return array<int|string, string|\Closure> */
    private function runCounts(): array
    {
        return [
            'runs',
            'runs as pending_runs_count' => fn ($query) => $query->where('status', BacktestStatus::Pending->value),
            'runs as running_runs_count' => fn ($query) => $query->where('status', BacktestStatus::Running->value),
            'runs as active_runs_count' => fn ($query) => $query->whereIn('status', [
                BacktestStatus::Pending->value,
                BacktestStatus::Running->value,
            ]),
            'runs as completed_runs_count' => fn ($query) => $query->where('status', BacktestStatus::Completed->value),
            'runs as failed_runs_count' => fn ($query) => $query->where('status', BacktestStatus::Failed->value),
        ];
    }
}
