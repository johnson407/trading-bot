<?php

namespace App\Actions;

use App\Domain\Risk\Exceptions\LiveCredentialConflictException;
use App\Domain\Risk\LiveCredentialPolicy;
use App\Models\ExchangeCredential;
use App\Models\User;
use App\Services\Exchange\ExchangeAccountSnapshotService;
use Illuminate\Database\UniqueConstraintViolationException;
use Illuminate\Support\Facades\DB;
use Illuminate\Validation\ValidationException;
use InvalidArgumentException;

class SaveExchangeCredential
{
    public function __construct(
        private readonly ExchangeAccountSnapshotService $snapshots,
        private readonly LiveCredentialPolicy $liveCredentials,
    ) {}

    /**
     * Create a labeled credential or update an existing one by id.
     *
     * Omitted key/secret values keep the current encrypted values so a
     * label-only edit never re-encrypts or rotates a live credential.
     */
    public function handle(
        User $user,
        string $exchange,
        string $label,
        ?string $apiKey = null,
        ?string $apiSecret = null,
        ?string $passphrase = null,
        bool $testnet = true,
        ?ExchangeCredential $credential = null,
    ): ExchangeCredential {
        try {
            $credential = DB::transaction(function () use ($user, $exchange, $label, $apiKey, $apiSecret, $passphrase, $testnet, $credential): ExchangeCredential {
                if ($credential instanceof ExchangeCredential && $credential->exists) {
                    /** @var ExchangeCredential $locked */
                    $locked = ExchangeCredential::query()
                        ->whereKey($credential->getKey())
                        ->lockForUpdate()
                        ->firstOrFail();

                    if ($locked->user_id !== $user->id) {
                        throw LiveCredentialConflictException::invalidSelection('The selected credential belongs to another user.');
                    }

                    if ($locked->isRevoked()) {
                        throw LiveCredentialConflictException::revokedMutation();
                    }

                    $this->assertLabelAvailable($user, $label, (int) $locked->getKey());

                    $changingSecrets = ($apiKey !== null && $apiKey !== '' && $apiKey !== $locked->api_key)
                        || ($apiSecret !== null && $apiSecret !== '' && $apiSecret !== $locked->api_secret)
                        || ($passphrase !== null && $passphrase !== $locked->passphrase);
                    $changingTestnet = $testnet !== $locked->testnet;

                    if ($changingSecrets || $changingTestnet) {
                        $this->liveCredentials->assertCanMutate($locked);
                    }

                    $locked->label = $label;
                    $locked->testnet = $testnet;

                    if ($apiKey !== null && $apiKey !== '') {
                        $locked->api_key = $apiKey;
                    }

                    if ($apiSecret !== null && $apiSecret !== '') {
                        $locked->api_secret = $apiSecret;
                    }

                    if ($passphrase !== null) {
                        $locked->passphrase = $passphrase;
                    }

                    $locked->save();

                    return $locked;
                }

                if ($apiKey === null || $apiKey === '' || $apiSecret === null || $apiSecret === '') {
                    throw new InvalidArgumentException('An API key and secret are required when creating a credential.');
                }

                $this->assertLabelAvailable($user, $label);

                return ExchangeCredential::query()->create([
                    'user_id' => $user->id,
                    'exchange' => $exchange,
                    'label' => $label,
                    'api_key' => $apiKey,
                    'api_secret' => $apiSecret,
                    'passphrase' => $passphrase,
                    'testnet' => $testnet,
                ]);
            });
        } catch (UniqueConstraintViolationException) {
            throw ValidationException::withMessages([
                'label' => 'You already have a credential with this label.',
            ]);
        }

        $credential->refresh();

        // The cache key includes updated_at; forgetting the current key also
        // clears a cooldown when the credential changes in the same second.
        $this->snapshots->forget($credential);

        return $credential;
    }

    private function assertLabelAvailable(User $user, string $label, ?int $exceptId = null): void
    {
        $exists = ExchangeCredential::query()
            ->where('user_id', $user->id)
            ->where('label', $label)
            ->when($exceptId !== null, fn ($query) => $query->whereKeyNot($exceptId))
            ->exists();

        if ($exists) {
            throw ValidationException::withMessages([
                'label' => 'You already have a credential with this label.',
            ]);
        }
    }
}
