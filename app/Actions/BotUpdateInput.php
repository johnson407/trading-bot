<?php

namespace App\Actions;

/**
 * Presence-aware input for {@see UpdateBot}.
 *
 * The controller keeps the HTTP `has()` decisions at the boundary; the action
 * owns how provided and omitted values resolve against the locked row.
 */
final readonly class BotUpdateInput
{
    /**
     * @param  array<string, mixed>  $configuration
     */
    public function __construct(
        public string $name,
        public string $capitalAllocation,
        public array $configuration,
        public bool $confirmRunningEdit,
        public ?string $feeRate,
        public bool $feeRateProvided,
        public ?int $tickIntervalSeconds,
        public bool $tickIntervalProvided,
        public ?int $exchangeCredentialId = null,
        public bool $exchangeCredentialIdProvided = false,
    ) {}
}
