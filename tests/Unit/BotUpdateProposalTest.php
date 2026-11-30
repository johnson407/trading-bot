<?php

use App\Domain\Bot\BotUpdateProposal;

it('builds the proposed edit shape while trimming the name and preserving decimal strings', function () {
    $configuration = [
        'center_price' => '50000.0000000000000000',
        'levels_per_side' => 6,
    ];

    expect(BotUpdateProposal::build(
        name: '  Renamed grid  ',
        capitalAllocation: '1000.0000000000000000',
        feeRate: '0.00100000',
        tickIntervalSeconds: 45,
        configuration: $configuration,
    ))->toBe([
        'name' => 'Renamed grid',
        'capital_allocation' => '1000.0000000000000000',
        'fee_rate' => '0.00100000',
        'tick_interval_seconds' => 45,
        'configuration' => $configuration,
    ]);
});
