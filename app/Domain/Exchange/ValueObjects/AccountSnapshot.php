<?php

namespace App\Domain\Exchange\ValueObjects;

use DateTimeImmutable;
use DateTimeZone;

readonly class AccountSnapshot
{
    /**
     * @param  list<AccountMarket>  $markets
     * @param  list<AccountBalance>  $balances
     */
    public function __construct(
        public int $credentialId,
        public string $exchange,
        public bool $testnet,
        public DateTimeImmutable $capturedAt,
        public array $markets,
        public array $balances,
        public bool $balancesAvailable,
        public bool $truncated,
    ) {}

    /**
     * @param  list<AccountMarket>  $markets
     * @param  list<AccountBalance>  $balances
     */
    public static function make(
        int $credentialId,
        string $exchange,
        bool $testnet,
        DateTimeImmutable $capturedAt,
        array $markets,
        array $balances,
        bool $balancesAvailable = true,
        bool $truncated = false,
    ): self {
        return new self(
            $credentialId,
            $exchange,
            $testnet,
            $capturedAt->setTimezone(new DateTimeZone('UTC')),
            array_values($markets),
            array_values($balances),
            $balancesAvailable,
            $truncated,
        );
    }

    /** @return array<string, mixed> */
    public function toArray(): array
    {
        return [
            'credential_id' => $this->credentialId,
            'exchange' => $this->exchange,
            'testnet' => $this->testnet,
            'captured_at' => $this->capturedAt->format(DATE_ATOM),
            'markets' => array_map(fn (AccountMarket $market) => $market->toArray(), $this->markets),
            'balances' => array_map(fn (AccountBalance $balance) => $balance->toArray(), $this->balances),
            'balances_available' => $this->balancesAvailable,
            'truncated' => $this->truncated,
        ];
    }
}
