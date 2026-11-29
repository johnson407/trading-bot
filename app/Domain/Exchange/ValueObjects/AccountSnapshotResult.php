<?php

namespace App\Domain\Exchange\ValueObjects;

readonly class AccountSnapshotResult
{
    public function __construct(
        public bool $available,
        public ?AccountSnapshot $snapshot,
        public bool $stale = false,
        public ?int $retryAfterSeconds = null,
        public ?string $reason = null,
    ) {}

    public static function fresh(AccountSnapshot $snapshot, ?int $retryAfterSeconds = null): self
    {
        return new self(true, $snapshot, false, $retryAfterSeconds);
    }

    public static function stale(AccountSnapshot $snapshot, ?int $retryAfterSeconds = null): self
    {
        return new self(true, $snapshot, true, $retryAfterSeconds);
    }

    public static function unavailable(string $reason, ?int $retryAfterSeconds = null): self
    {
        return new self(false, null, false, $retryAfterSeconds, $reason);
    }

    /** @return array<string, mixed> */
    public function toArray(): array
    {
        return [
            'available' => $this->available,
            'stale' => $this->stale,
            'retry_after_seconds' => $this->retryAfterSeconds,
            'reason' => $this->reason,
            'snapshot' => $this->snapshot?->toArray(),
        ];
    }
}
