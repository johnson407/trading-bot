<?php

namespace App\Actions;

use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Exchange\ExchangeAccountSnapshotService;

class SaveExchangeCredential
{
    public function __construct(private readonly ExchangeAccountSnapshotService $snapshots) {}

    /**
     * Create or replace the user's credential for an exchange.
     */
    public function handle(
        User $user,
        string $exchange,
        string $apiKey,
        string $apiSecret,
        ?string $passphrase = null,
        bool $testnet = true,
    ): ExchangeCredential {
        $credential = ExchangeCredential::query()->updateOrCreate(
            ['user_id' => $user->id, 'exchange' => $exchange],
            [
                'api_key' => $apiKey,
                'api_secret' => $apiSecret,
                'passphrase' => $passphrase,
                'testnet' => $testnet,
            ],
        );

        $credential->refresh();

        // The cache key already includes updated_at; forgetting the current key
        // also clears a cooldown when the credential changes in the same second.
        $this->snapshots->forget($credential);

        return $credential;
    }
}
