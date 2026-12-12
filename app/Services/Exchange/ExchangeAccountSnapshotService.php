<?php

namespace App\Services\Exchange;

use App\Domain\Exchange\Contracts\ExchangeAccountReader;
use App\Domain\Exchange\Enums\ExchangeErrorType;
use App\Domain\Exchange\Exceptions\ExchangeException;
use App\Domain\Exchange\ValueObjects\AccountSnapshot;
use App\Domain\Exchange\ValueObjects\AccountSnapshotResult;
use App\Models\ExchangeCredential;
use Illuminate\Support\Facades\Cache;
use InvalidArgumentException;
use Throwable;

class ExchangeAccountSnapshotService
{
    public function __construct(private readonly ExchangeAccountReader $reader) {}

    /**
     * Read an already-cached snapshot without making an exchange call.
     */
    public function cached(ExchangeCredential $credential): ?AccountSnapshotResult
    {
        $this->assertUsable($credential);
        $snapshot = $this->stored($credential);

        return $snapshot === null ? null : $this->resultFor($snapshot);
    }

    /**
     * Return a fresh snapshot, or attempt one refresh when the cached copy is
     * stale. A cold cache is filled on demand.
     */
    public function read(ExchangeCredential $credential): AccountSnapshotResult
    {
        $this->assertUsable($credential);
        $snapshot = $this->stored($credential);

        if ($snapshot !== null && $this->isFresh($snapshot)) {
            return $this->resultFor($snapshot);
        }

        return $this->attempt($credential, $snapshot);
    }

    /**
     * Explicit refresh. Inside the cooldown the cached copy is returned and the
     * exchange is not called.
     */
    public function refresh(ExchangeCredential $credential): AccountSnapshotResult
    {
        $this->assertUsable($credential);
        $snapshot = $this->stored($credential);
        $retryAfter = $this->cooldownRemaining($credential);

        if ($retryAfter > 0) {
            return $snapshot === null
                ? AccountSnapshotResult::unavailable('cooldown', $retryAfter)
                : $this->resultFor($snapshot, $retryAfter);
        }

        return $this->attempt($credential, $snapshot);
    }

    public function forget(ExchangeCredential $credential): void
    {
        Cache::forget($this->key($credential));
        Cache::forget($this->cooldownKey($credential));
    }

    public function key(ExchangeCredential $credential): string
    {
        return 'exchange-account:'.$credential->id.':'.($credential->updated_at?->getTimestamp() ?? 0);
    }

    public function cooldownKey(ExchangeCredential $credential): string
    {
        return 'exchange-account-refresh:'.$credential->id.':'.($credential->updated_at?->getTimestamp() ?? 0);
    }

    private function assertUsable(ExchangeCredential $credential): void
    {
        if ($credential->isRevoked()) {
            throw new InvalidArgumentException('A revoked exchange credential cannot provide an account snapshot.');
        }
    }

    private function attempt(ExchangeCredential $credential, ?AccountSnapshot $cached): AccountSnapshotResult
    {
        $cooldown = max(1, (int) config('trading.account_snapshot.refresh_cooldown_seconds', 10));
        $now = $this->now();

        if (! Cache::add($this->cooldownKey($credential), $now + $cooldown, $cooldown)) {
            $retryAfter = $this->cooldownRemaining($credential);

            return $cached === null
                ? AccountSnapshotResult::unavailable('cooldown', $retryAfter)
                : $this->resultFor($cached, $retryAfter);
        }

        try {
            $snapshot = $this->reader->snapshot($credential);
        } catch (Throwable $exception) {
            $reason = $exception instanceof ExchangeException
                && $exception->type === ExchangeErrorType::Authentication
                ? 'authentication'
                : 'unavailable';

            if ($cached !== null) {
                return AccountSnapshotResult::stale($cached, $this->cooldownRemaining($credential));
            }

            return AccountSnapshotResult::unavailable($reason, $this->cooldownRemaining($credential));
        }

        $staleSeconds = max(1, (int) config('trading.account_snapshot.stale_seconds', 300));

        Cache::put($this->key($credential), $snapshot, $staleSeconds);

        return $this->resultFor($snapshot);
    }

    private function stored(ExchangeCredential $credential): ?AccountSnapshot
    {
        $snapshot = Cache::get($this->key($credential));

        if (! $snapshot instanceof AccountSnapshot) {
            return null;
        }

        if ($this->age($snapshot) > $this->staleSeconds()) {
            Cache::forget($this->key($credential));

            return null;
        }

        return $snapshot;
    }

    private function resultFor(
        AccountSnapshot $snapshot,
        ?int $retryAfter = null,
    ): AccountSnapshotResult {
        return $this->isFresh($snapshot)
            ? AccountSnapshotResult::fresh($snapshot, $retryAfter)
            : AccountSnapshotResult::stale($snapshot, $retryAfter);
    }

    private function isFresh(AccountSnapshot $snapshot): bool
    {
        $ttl = max(1, (int) config('trading.account_snapshot.cache_ttl_seconds', 30));

        return $this->age($snapshot) <= $ttl;
    }

    private function age(AccountSnapshot $snapshot): int
    {
        return max(0, $this->now() - $snapshot->capturedAt->getTimestamp());
    }

    private function staleSeconds(): int
    {
        return max(1, (int) config('trading.account_snapshot.stale_seconds', 300));
    }

    private function cooldownRemaining(ExchangeCredential $credential): int
    {
        $expiresAt = Cache::get($this->cooldownKey($credential));

        if (! is_numeric($expiresAt)) {
            return 0;
        }

        return max(0, (int) $expiresAt - $this->now());
    }

    private function now(): int
    {
        return now()->getTimestamp();
    }
}
