<?php

namespace App\Domain\Exchange\ValueObjects;

use App\Domain\Support\Decimal;

readonly class AccountMarket
{
    public function __construct(
        public string $symbol,
        public string $base,
        public string $quote,
        public bool $active,
        public int $pricePrecision,
        public int $amountPrecision,
        public ?Decimal $minAmount,
        public ?Decimal $minNotional,
    ) {}

    public static function make(
        string $symbol,
        string $base,
        string $quote,
        bool $active = true,
        int $pricePrecision = 8,
        int $amountPrecision = 8,
        Decimal|string|null $minAmount = null,
        Decimal|string|null $minNotional = null,
    ): self {
        return new self(
            $symbol,
            $base,
            $quote,
            $active,
            $pricePrecision,
            $amountPrecision,
            $minAmount === null ? null : Decimal::of($minAmount),
            $minNotional === null ? null : Decimal::of($minNotional),
        );
    }

    /** @return array<string, mixed> */
    public function toArray(): array
    {
        return [
            'symbol' => $this->symbol,
            'base' => $this->base,
            'quote' => $this->quote,
            'active' => $this->active,
            'price_precision' => $this->pricePrecision,
            'amount_precision' => $this->amountPrecision,
            'min_amount' => $this->minAmount?->toString(),
            'min_notional' => $this->minNotional?->toString(),
        ];
    }
}
