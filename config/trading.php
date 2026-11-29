<?php

return [
    /*
    |--------------------------------------------------------------------------
    | Live trading gate
    |--------------------------------------------------------------------------
    |
    | Live orders are disabled unless this is explicitly enabled. Even when
    | enabled, a bot must be created with confirmation data and pass the
    | balance check before it can trade real funds.
    |
    */
    'live_enabled' => (bool) env('TRADING_LIVE_ENABLED', false),

    'default_exchange' => env('TRADING_DEFAULT_EXCHANGE', 'binance'),

    /*
    |--------------------------------------------------------------------------
    | Exchange allowlist
    |--------------------------------------------------------------------------
    |
    | Only these CCXT exchange ids may be selected when creating a bot. Add
    | more ids as a comma-separated list in TRADING_EXCHANGES, for example
    | "binance,kraken".
    |
    */
    'exchanges' => array_values(array_filter(array_map(
        'trim',
        explode(',', (string) env('TRADING_EXCHANGES', 'binance')),
    ))),

    'paper' => [
        // Paper fills happen at the limit price. Fees are a fraction of
        // notional, e.g. 0.001 for 0.1%.
        'fee_rate' => env('TRADING_PAPER_FEE_RATE', '0'),
    ],

    'market_data' => [
        // Previews and the "use current price" control share a short cache so
        // the form does not hammer the exchange on every keystroke.
        'cache_seconds' => (int) env('TRADING_MARKET_DATA_CACHE_SECONDS', 60),
    ],

    'account_snapshot' => [
        // Read-only market and balance discovery for the create page. Entries
        // stay in cache for the stale window; freshness is derived from the
        // snapshot capture time.
        'cache_ttl_seconds' => (int) env('TRADING_ACCOUNT_CACHE_TTL', 30),
        'stale_seconds' => (int) env('TRADING_ACCOUNT_STALE_SECONDS', 300),
        'refresh_cooldown_seconds' => (int) env('TRADING_ACCOUNT_REFRESH_COOLDOWN', 10),
        'max_markets' => (int) env('TRADING_ACCOUNT_MAX_MARKETS', 300),
        'capital_reserve_percent' => env('TRADING_ACCOUNT_RESERVE_PERCENT', '2'),
        'capital_reserve_min_quote' => env('TRADING_ACCOUNT_RESERVE_MIN_QUOTE', '0'),
    ],

    'grid_activity' => [
        // Fixed window definitions keep the chart and its price resolution in
        // sync. Candles are requested only for the selected window and are
        // cached briefly so a page refresh does not hammer the exchange.
        'ranges' => [
            '1h' => ['timeframe' => '1m', 'limit' => 60, 'seconds' => 3600],
            '6h' => ['timeframe' => '5m', 'limit' => 72, 'seconds' => 21600],
            '24h' => ['timeframe' => '5m', 'limit' => 288, 'seconds' => 86400],
            '7d' => ['timeframe' => '1h', 'limit' => 168, 'seconds' => 604800],
        ],
        'default_range' => '24h',
        'cache_seconds' => 60,
        'failure_cache_seconds' => 30,
        'request_timeout_ms' => 5000,
        'max_attempts' => 1,
        'max_markers' => 2000,
        'max_grids' => 200,
    ],

    'tick' => [
        'interval_seconds' => (int) env('TRADING_TICK_INTERVAL', 10),
        'stale_after_seconds' => (int) env('TRADING_STALE_TICK_SECONDS', 180),
    ],

    'health' => [
        'check_interval_seconds' => (int) env('TRADING_HEALTH_CHECK_SECONDS', 30),
    ],

    'balances' => [
        'sync_interval_seconds' => (int) env('TRADING_BALANCE_SYNC_SECONDS', 60),
    ],

    'exchange' => [
        'timeout_ms' => (int) env('TRADING_EXCHANGE_TIMEOUT_MS', 15000),
        'rate_limit_ms' => (int) env('TRADING_EXCHANGE_RATE_LIMIT_MS', 1000),
        'max_retries' => (int) env('TRADING_EXCHANGE_MAX_RETRIES', 3),
        'retry_delay_ms' => (int) env('TRADING_EXCHANGE_RETRY_DELAY_MS', 250),
        'sandbox' => (bool) env('TRADING_EXCHANGE_SANDBOX', false),
    ],

    'orders' => [
        'sync_interval_seconds' => (int) env('TRADING_ORDER_SYNC_SECONDS', 5),
    ],

    'reconciliation' => [
        // Absolute quantity tolerance for comparing local and exchange balances.
        'tolerance' => env('TRADING_RECONCILIATION_TOLERANCE', '0.0001'),
    ],

    'failure' => [
        'max_consecutive' => (int) env('TRADING_MAX_CONSECUTIVE_FAILURES', 3),
    ],

    'capacity' => [
        'target_bots' => 10,
    ],
];
