<?php

namespace App\Domain\Grid;

use App\Domain\Exchange\ValueObjects\MarketData;
use App\Domain\Support\Decimal;
use App\Domain\Support\Symbol;
use InvalidArgumentException;

/**
 * Computes the quote-asset capital floor and untouched default for a setup.
 *
 * Quick setup derives the order size from capital, so its floor is based on
 * the preset utilization. Advanced setup uses the order quantity the user
 * submitted; a quantity below the venue minimum amount remains an
 * `order_quantity` rejection rather than inflating the capital floor.
 */
final class SetupCapital
{
    public function plan(
        string $symbol,
        ?MarketData $market,
        Decimal|string|null $centerPrice,
        int $levelsPerSide,
        Decimal|string|null $orderQuantity,
        bool $quick = true,
        Decimal|string|null $presetUtilization = null,
    ): SetupCapitalPlan {
        $buffer = $this->decimalConfig('bot_setup.viability_buffer', '1.25');
        $defaultUtilization = $this->decimalConfig('bot_setup.default_utilization', '0.8');
        $utilization = $this->positiveDecimal($presetUtilization) ?? $defaultUtilization;

        try {
            $quote = Symbol::quote($symbol);
        } catch (InvalidArgumentException) {
            return new SetupCapitalPlan('', null, null, $utilization, $buffer);
        }

        $minimum = $this->minimum(
            market: $market,
            centerPrice: $centerPrice,
            levelsPerSide: $levelsPerSide,
            orderQuantity: $orderQuantity,
            quick: $quick,
            utilization: $utilization,
        );

        return new SetupCapitalPlan(
            quote: $quote,
            minimum: $minimum,
            default: $this->defaultFor($quote, $minimum, $buffer),
            utilization: $utilization,
            buffer: $buffer,
        );
    }

    private function minimum(
        ?MarketData $market,
        Decimal|string|null $centerPrice,
        int $levelsPerSide,
        Decimal|string|null $orderQuantity,
        bool $quick,
        Decimal $utilization,
    ): ?Decimal {
        if ($market === null || $levelsPerSide < 1) {
            return null;
        }

        $center = $this->positiveDecimal($centerPrice);

        if ($center === null) {
            return null;
        }

        if ($quick) {
            if (! $utilization->isPositive()) {
                return null;
            }

            $perLevel = $market->minNotional->max($center->mul($market->minAmount));
            $minimum = $perLevel->mul((string) $levelsPerSide)->div($utilization);
        } else {
            $order = $this->positiveDecimal($orderQuantity);

            if ($order === null) {
                return null;
            }

            $perLevel = $market->minNotional->max($order->mul($center));
            $minimum = $perLevel->mul((string) $levelsPerSide);
        }

        return $minimum->isPositive() ? $minimum : null;
    }

    private function defaultFor(string $quote, ?Decimal $minimum, Decimal $buffer): ?Decimal
    {
        $configured = config('bot_setup.quote_capital_defaults.'.$quote);

        if ($configured !== null) {
            $default = Decimal::of($configured)->max($minimum ?? '0');

            return $default->isPositive() ? $default : null;
        }

        if ($minimum === null) {
            return null;
        }

        $default = $minimum->mul($buffer);

        return $default->isPositive() ? $default : null;
    }

    private function positiveDecimal(mixed $value): ?Decimal
    {
        if ($value === null) {
            return null;
        }

        try {
            $decimal = Decimal::of($value);
        } catch (InvalidArgumentException) {
            return null;
        }

        return $decimal->isPositive() ? $decimal : null;
    }

    private function decimalConfig(string $key, string $fallback): Decimal
    {
        try {
            $value = Decimal::of(config($key, $fallback));

            return $value->isPositive() ? $value : Decimal::of($fallback);
        } catch (InvalidArgumentException) {
            return Decimal::of($fallback);
        }
    }
}
