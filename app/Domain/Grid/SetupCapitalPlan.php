<?php

namespace App\Domain\Grid;

use App\Domain\Support\Decimal;

/**
 * The capital policy for a selected symbol and setup.
 *
 * `minimum` is the smallest amount that can fund the ladder at the venue's
 * minimum amount/notional. `default` is the amount the create form uses when
 * capital is untouched: a configured stablecoin default, or the minimum plus
 * the configured buffer for other quotes.
 */
final readonly class SetupCapitalPlan
{
    public function __construct(
        public string $quote,
        public ?Decimal $minimum,
        public ?Decimal $default,
        public Decimal $utilization,
        public Decimal $buffer,
    ) {}

    public function isBelowMinimum(Decimal|string $capital): bool
    {
        return $this->minimum !== null && Decimal::of($capital)->lessThan($this->minimum);
    }

    public function minimumMessage(): ?string
    {
        if ($this->minimum === null) {
            return null;
        }

        return sprintf(
            'Capital allocation must be at least %s %s for this setup.',
            $this->minimum->toString(),
            $this->quote === '' ? 'quote units' : $this->quote,
        );
    }

    /** @return array{quote: string, minimum: string|null, default: string|null} */
    public function toArray(): array
    {
        return [
            'quote' => $this->quote,
            'minimum' => $this->minimum?->toString(),
            'default' => $this->default?->toString(),
        ];
    }
}
