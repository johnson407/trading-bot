<?php

namespace App\Actions;

use App\Models\ExchangeCredential;
use App\Services\Exchange\ExchangeAccountSnapshotService;

class DeleteExchangeCredential
{
    public function __construct(private readonly ExchangeAccountSnapshotService $snapshots) {}

    public function handle(ExchangeCredential $credential): void
    {
        $this->snapshots->forget($credential);

        $credential->delete();
    }
}
