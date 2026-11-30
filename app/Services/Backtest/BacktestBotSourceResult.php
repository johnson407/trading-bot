<?php

namespace App\Services\Backtest;

final readonly class BacktestBotSourceResult
{
    /**
     * @param  array<string, mixed>|null  $values
     */
    public function __construct(
        public bool $usable,
        public BacktestBotSourceReason $reason,
        public ?array $values,
        public bool $exchangeAllowed,
    ) {}
}
