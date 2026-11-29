<?php

it('documents configuration keys that exist', function () {
    $docs = file_get_contents(base_path('docs/exchanges.md'));

    $keys = [
        'trading.default_exchange',
        'trading.live_enabled',
        'trading.paper.fee_rate',
        'trading.exchange.timeout_ms',
        'trading.exchange.rate_limit_ms',
        'trading.exchange.max_retries',
        'trading.exchange.retry_delay_ms',
        'trading.exchange.sandbox',
        'trading.failure.max_consecutive',
        'trading.reconciliation.tolerance',
        'trading.orders.sync_interval_seconds',
        'trading.account_snapshot.cache_ttl_seconds',
        'trading.account_snapshot.stale_seconds',
        'trading.account_snapshot.refresh_cooldown_seconds',
        'trading.account_snapshot.max_markets',
        'trading.account_snapshot.capital_reserve_percent',
        'trading.account_snapshot.capital_reserve_min_quote',
        'trading.grid_activity.default_range',
        'trading.grid_activity.cache_seconds',
        'trading.grid_activity.failure_cache_seconds',
        'trading.grid_activity.request_timeout_ms',
        'trading.grid_activity.max_attempts',
        'trading.grid_activity.max_markers',
        'trading.grid_activity.max_grids',
    ];

    foreach ($keys as $key) {
        expect($docs)->toContain($key)
            ->and(config()->has($key))->toBeTrue();
    }

    expect($docs)->toContain('| `trading.tick.interval_seconds` | `TRADING_TICK_INTERVAL` | `10` |')
        ->and($docs)->toContain('| `trading.account_snapshot.cache_ttl_seconds` | `TRADING_ACCOUNT_CACHE_TTL` | `30` |')
        ->and($docs)->toContain('| `trading.account_snapshot.capital_reserve_percent` | `TRADING_ACCOUNT_RESERVE_PERCENT` | `2` |')
        ->and($docs)->toContain('TRADING_ACCOUNT_REFRESH_COOLDOWN')
        ->and($docs)->toContain('TRADING_ACCOUNT_MAX_MARKETS')
        ->and($docs)->toContain('TRADING_ACCOUNT_RESERVE_MIN_QUOTE')
        ->and($docs)->toContain('exchange-credentials.account-snapshot')
        ->and($docs)->toContain('ExchangeAccountSnapshotEndpointTest')
        ->and($docs)->toContain('ExchangeAccountSnapshotServiceTest')
        ->and($docs)->toContain('ExchangeAccountReaderTest')
        ->and($docs)->toContain('whole-account')
        ->and($docs)->toContain('sandbox funds')
        ->and($docs)->toContain('php artisan horizon')
        ->and($docs)->toContain('php artisan schedule:work')
        ->and($docs)->toContain('TRADING_LIVE_ENABLED')
        ->and($docs)->toContain('CCXT');
});
