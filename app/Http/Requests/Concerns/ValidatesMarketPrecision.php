<?php

namespace App\Http\Requests\Concerns;

use App\Domain\Exchange\ValueObjects\MarketData;
use Illuminate\Validation\Validator;

/**
 * Rejects submitted price distances that the market's price precision cannot
 * represent. Missing market data skips the check, matching the engine's
 * optional-market behavior.
 */
trait ValidatesMarketPrecision
{
    protected function validateMarketPrecision(
        Validator $validator,
        ?MarketData $market,
        ?string $strategyKey = null,
        bool $quick = false,
    ): void {
        if ($market === null || $quick) {
            return;
        }

        $strategy = $strategyKey ?? (string) $this->input('strategy_key');
        $fields = [];

        if ($strategy === 'dynamic-grid') {
            // Dynamic grids own the shared spacing fields; trailing and other
            // strategy-only fields are hidden and must not fail validation.
            $fields = ['min_spacing', 'max_spacing', 'initial_spacing'];
        } else {
            if ((string) $this->input('spacing_type') === 'arithmetic') {
                $fields[] = 'spacing_value';
            }

            if ($strategy === 'trailing-grid') {
                $fields[] = 'trailing_distance';
            }
        }

        foreach ($fields as $field) {
            if (! $this->filled($field)) {
                continue;
            }

            $value = trim((string) $this->input($field));

            if (preg_match('/^\d+(?:\.(\d+))?$/', $value, $matches) !== 1) {
                continue;
            }

            $digits = strlen($matches[1] ?? '');

            if ($digits > $market->pricePrecision) {
                $validator->errors()->add(
                    $field,
                    sprintf(
                        'The %s cannot have more than %d decimal places for this symbol.',
                        str_replace('_', ' ', $field),
                        $market->pricePrecision,
                    ),
                );
            }
        }
    }
}
