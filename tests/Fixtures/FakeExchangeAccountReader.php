<?php

namespace Tests\Fixtures;

use App\Domain\Exchange\Contracts\ExchangeAccountReader;
use App\Domain\Exchange\ValueObjects\AccountBalance;
use App\Domain\Exchange\ValueObjects\AccountMarket;
use App\Domain\Exchange\ValueObjects\AccountSnapshot;
use App\Models\ExchangeCredential;
use DateTimeImmutable;
use DateTimeZone;
use Throwable;

class FakeExchangeAccountReader implements ExchangeAccountReader
{
    public int $calls = 0;

    /** @var list<AccountSnapshot|Throwable> */
    public array $results = [];

    public function __construct(
        private readonly ?AccountSnapshot $default = null,
        private readonly ?Throwable $error = null,
    ) {}

    public function snapshot(ExchangeCredential $credential): AccountSnapshot
    {
        $this->calls++;

        $next = array_shift($this->results);

        if ($next instanceof Throwable) {
            throw $next;
        }

        if ($next instanceof AccountSnapshot) {
            return $next;
        }

        if ($this->error !== null) {
            throw $this->error;
        }

        return $this->default ?? self::snapshotFor($credential);
    }

    public static function snapshotFor(
        ExchangeCredential $credential,
        ?DateTimeImmutable $capturedAt = null,
        bool $balancesAvailable = true,
    ): AccountSnapshot {
        return AccountSnapshot::make(
            $credential->id,
            $credential->exchange,
            (bool) $credential->testnet,
            $capturedAt ?? new DateTimeImmutable('now', new DateTimeZone('UTC')),
            [
                AccountMarket::make('BTC/USDT', 'BTC', 'USDT', minAmount: '0.000001', minNotional: '1'),
            ],
            $balancesAvailable
                ? [AccountBalance::make('USDT', '1000', '0', '1000')]
                : [],
            $balancesAvailable,
        );
    }
}
