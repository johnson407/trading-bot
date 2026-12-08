<?php

/**
 * Capital defaults for the create-bot setup flow.
 *
 * Values that participate in monetary calculations are decimal strings so
 * App\Domain\Support\Decimal never receives a float. Quote defaults are
 * integers because they are whole quote units.
 */
return [
    'quote_capital_defaults' => [
        'USD' => 1000,
        'USDT' => 1000,
        'USDC' => 1000,
        'BUSD' => 1000,
        'FDUSD' => 1000,
        'TUSD' => 1000,
        'DAI' => 1000,
    ],

    'viability_buffer' => '1.25',

    'default_utilization' => '0.8',
];
