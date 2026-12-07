<?php

use App\Models\ExchangeCredential;
use Illuminate\Foundation\Testing\RefreshDatabase;

uses(RefreshDatabase::class);

it('seeds the demo stack with a labeled credential', function () {
    $this->seed();

    $credential = ExchangeCredential::query()->firstOrFail();

    expect($credential->label)->toBe('Demo Binance testnet')
        ->and($credential->testnet)->toBeTrue();
});
