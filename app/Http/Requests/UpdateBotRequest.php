<?php

namespace App\Http\Requests;

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Domain\Grid\Exceptions\GridPlanUnavailableException;
use App\Domain\Grid\ValueObjects\GridPlanProblem;
use App\Domain\Grid\ValueObjects\GridPlanRequest;
use App\Domain\Risk\RiskLimitService;
use App\Domain\Support\Decimal;
use App\Http\Requests\Concerns\BuildsStrategyConfiguration;
use App\Models\Bot;
use App\Services\Engine\GridPlanClient;
use App\Services\Exchange\MarketDataResolver;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;

class UpdateBotRequest extends FormRequest
{
    use BuildsStrategyConfiguration;

    public function authorize(): bool
    {
        $bot = $this->route('bot');

        return $bot instanceof Bot && $this->user()?->can('update', $bot) === true;
    }

    /** @return array<string, mixed> */
    public function rules(): array
    {
        return [
            'name' => ['required', 'string', 'max:120'],
            'capital_allocation' => ['required', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'fee_rate' => ['sometimes', 'nullable', 'numeric', 'min:0', 'max:0.1'],
            'tick_interval_seconds' => ['sometimes', 'integer', 'min:1', 'max:3600'],
            'exchange_credential_id' => [
                'bail',
                'sometimes',
                'nullable',
                'integer',
                Rule::exists('exchange_credentials', 'id')->where(
                    fn ($query) => $query->where('user_id', $this->user()?->id),
                ),
            ],
            'center_price' => ['required', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'level_count' => ['required', 'integer', 'min:1', 'max:50'],
            'spacing_type' => [
                'nullable',
                Rule::requiredIf(fn () => $this->route('bot')?->strategy_key !== 'dynamic-grid'),
                Rule::in(['arithmetic', 'geometric']),
            ],
            'spacing_value' => [
                'nullable',
                Rule::requiredIf(fn () => $this->route('bot')?->strategy_key !== 'dynamic-grid'),
                'regex:/^\d+(\.\d+)?$/',
                'gt:0',
            ],
            'order_quantity' => ['required', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'trailing_distance' => ['nullable', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'size_multiplier' => ['nullable', 'numeric', 'gt:1'],
            'max_order_quantity' => ['nullable', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'max_increases' => ['nullable', 'integer', 'min:0'],
            'min_spacing' => ['nullable', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'max_spacing' => ['nullable', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'initial_spacing' => ['nullable', 'regex:/^\d+(\.\d+)?$/', 'gt:0'],
            'volatility_multiplier' => ['nullable', 'numeric', 'gt:0'],
            'recalculation_interval_seconds' => ['nullable', 'integer', 'min:1'],
            'spacing_hysteresis_percent' => ['nullable', 'numeric', 'regex:/^\d+(\.\d+)?$/', 'min:0', 'max:90'],
            'confirm_running_edit' => [
                'nullable',
                Rule::requiredIf(fn () => $this->requiresRunningConfirmation()),
                Rule::when(fn () => $this->requiresRunningConfirmation(), ['accepted']),
            ],
        ];
    }

    public function withValidator(Validator $validator): void
    {
        $validator->after(function (Validator $validator) {
            /** @var Bot|null $bot */
            $bot = $this->route('bot');

            $this->validateStrategyFields($validator, $bot?->strategy_key);

            if ($bot === null || $validator->errors()->isNotEmpty()) {
                return;
            }

            try {
                $plan = app(GridPlanClient::class)->evaluate($this->gridPlanRequest($bot));
            } catch (GridPlanUnavailableException $exception) {
                $validator->errors()->add('strategy_key', $exception->getMessage());

                return;
            }

            foreach ($this->planErrors($plan->errors(), $bot) as $problem) {
                $validator->errors()->add($problem->field ?? 'strategy_key', $problem->message);
            }
        });
    }

    private function requiresRunningConfirmation(): bool
    {
        $bot = $this->route('bot');

        return $bot instanceof Bot && $bot->isRunning() && ! $bot->isLive();
    }

    /**
     * Unrelated edits of a bot whose stored center has become stale must stay
     * editable. Validation drops only the blocking scale error; the edit
     * preview surfaces the same condition as the band advisory.
     *
     * @param  list<GridPlanProblem>  $problems
     * @return list<GridPlanProblem>
     */
    private function planErrors(array $problems, Bot $bot): array
    {
        if (! $this->centerUnchanged($bot)) {
            return $problems;
        }

        return array_values(array_filter(
            $problems,
            fn ($problem) => $problem->code !== 'plan.center_price_scale',
        ));
    }

    private function centerUnchanged(Bot $bot): bool
    {
        $stored = $bot->strategyConfig?->configuration['center_price'] ?? null;

        if ($stored === null || ! $this->filled('center_price')) {
            return false;
        }

        return Decimal::of((string) $this->input('center_price'))->equals((string) $stored);
    }

    /** @return array<string, mixed> */
    public function strategyConfiguration(Bot $bot): array
    {
        return $this->buildStrategyConfiguration($bot->strategy_key);
    }

    public function gridPlanRequest(Bot $bot, ?MarketData $market = null): GridPlanRequest
    {
        // Resolve market data once when the submitted center is being changed
        // and the preview cache is cold; an unchanged center keeps the
        // non-blocking cached path so unrelated edits stay cheap.
        $market ??= $this->centerUnchanged($bot)
            ? app(MarketDataResolver::class)->cached($bot->exchange, $bot->symbol)
            : app(MarketDataResolver::class)->resolve($bot->exchange, $bot->symbol);

        return new GridPlanRequest(
            strategyKey: $bot->strategy_key,
            configuration: $this->strategyConfiguration($bot),
            symbol: $bot->symbol,
            capitalAllocation: (string) $this->input('capital_allocation'),
            baseInventory: $bot->base_inventory,
            marketPrice: $market?->last,
            limits: app(RiskLimitService::class)->effectiveForBot($bot),
            market: $market,
        );
    }
}
