<?php

namespace App\Actions;

use App\Domain\Risk\LiveCredentialPolicy;
use App\Models\ExchangeCredential;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Support\Facades\DB;

class RevokeExchangeCredential
{
    public function __construct(
        private readonly ExchangeAccountSnapshotService $snapshots,
        private readonly LiveCredentialPolicy $liveCredentials,
    ) {}

    public function handle(ExchangeCredential $credential): ExchangeCredential
    {
        $revoked = DB::transaction(function () use ($credential): ExchangeCredential {
            /** @var ExchangeCredential $locked */
            $locked = ExchangeCredential::query()
                ->whereKey($credential->getKey())
                ->lockForUpdate()
                ->firstOrFail();

            $this->liveCredentials->assertCanMutate($locked);

            $locked->forceFill([
                'api_key' => '',
                'api_secret' => '',
                'passphrase' => null,
                'revoked_at' => now(),
            ])->save();

            return $locked;
        });

        $this->snapshots->forget($revoked->refresh());

        return $revoked;
    }
}
