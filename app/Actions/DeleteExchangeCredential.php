<?php

namespace App\Actions;

use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Models\Bot;
use App\Models\ExchangeCredential;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Support\Facades\DB;

class DeleteExchangeCredential
{
    public function __construct(private readonly ExchangeAccountSnapshotService $snapshots) {}

    public function handle(ExchangeCredential $credential): void
    {
        DB::transaction(function () use ($credential): void {
            /** @var ExchangeCredential $locked */
            $locked = ExchangeCredential::query()
                ->whereKey($credential->getKey())
                ->lockForUpdate()
                ->firstOrFail();

            if (Bot::withTrashed()->where('exchange_credential_id', $locked->id)->exists()) {
                throw LiveCredentialConflictException::invalidSelection(
                    'This credential is referenced by bot history. Revoke it instead of deleting it.',
                );
            }

            $this->snapshots->forget($locked);

            $locked->delete();
        });
    }
}
