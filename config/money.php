<?php

return [

    /*
    |--------------------------------------------------------------------------
    | USD-like quote assets
    |--------------------------------------------------------------------------
    |
    | Monetary values quoted in these assets keep the familiar two-decimal
    | presentation. Non-zero dust below 0.01 is shown as "<0.01" instead of
    | being collapsed to zero.
    |
    */

    'usd_like_quotes' => [
        'USD',
        'USDT',
        'USDC',
        'BUSD',
        'FDUSD',
        'TUSD',
        'DAI',
    ],

    /*
    |--------------------------------------------------------------------------
    | Display precision
    |--------------------------------------------------------------------------
    |
    | Amounts may extend to the storage precision when rounding at their
    | normal precision would hide a non-zero value. Prices fall back to the
    | adaptive price precision when a market does not report one.
    |
    */

    'max_fraction_digits' => 16,

    'default_price_fraction_digits' => 8,

];
