<?php

namespace App\Domain\Bot;

/**
 * Builds the five-key proposed-edit shape consumed by {@see BotEditDiff}.
 *
 * Callers resolve their own presence and fallback rules before calling this
 * builder; sharing only the array shape keeps preview and update semantics
 * independent.
 */
final class BotUpdateProposal
{
    /**
     * @param  array<string, mixed>  $configuration
     * @return array{name: string, capital_allocation: string, fee_rate: string, tick_interval_seconds: int, configuration: array<string, mixed>}
     */
    public static function build(
        string $name,
        string $capitalAllocation,
        string $feeRate,
        int $tickIntervalSeconds,
        array $configuration,
    ): array {
        return [
            'name' => trim($name),
            'capital_allocation' => $capitalAllocation,
            'fee_rate' => $feeRate,
            'tick_interval_seconds' => $tickIntervalSeconds,
            'configuration' => $configuration,
        ];
    }
}
