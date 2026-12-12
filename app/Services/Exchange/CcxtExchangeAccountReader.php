<?php

namespace App\Services\Exchange;

use App\Domain\Exchange\Contracts\ExchangeAccountReader;
use App\Domain\Exchange\ExchangeErrorMapper;
use App\Domain\Exchange\ValueObjects\AccountBalance;
use App\Domain\Exchange\ValueObjects\AccountMarket;
use App\Domain\Exchange\ValueObjects\AccountSnapshot;
use App\Domain\Support\Decimal;
use App\Domain\Support\Number;
use App\Models\ExchangeCredential;
use DateTimeImmutable;
use DateTimeZone;
use Illuminate\Support\Facades\Log;
use Throwable;

class CcxtExchangeAccountReader implements ExchangeAccountReader
{
    /** @var callable|null */
    private $clientFactory;

    public function __construct(
        private readonly ?ExchangeErrorMapper $mapper = null,
        ?callable $clientFactory = null,
        private readonly ?int $timeoutMs = null,
    ) {
        $this->clientFactory = $clientFactory;
    }

    public function snapshot(ExchangeCredential $credential): AccountSnapshot
    {
        $client = $this->client($credential);

        try {
            $rows = $client->load_markets();
        } catch (Throwable $exception) {
            throw $this->mapper()->map($exception, $credential->exchange, 'accountSnapshotMarkets');
        }

        [$markets, $truncated] = $this->mapMarkets(is_array($rows) ? $rows : []);

        $balances = [];
        $balancesAvailable = true;

        try {
            $balance = $client->fetch_balance();
            $balances = $this->mapBalances(is_array($balance) ? $balance : []);
        } catch (Throwable $exception) {
            $balancesAvailable = false;
            $failure = $this->mapper()->map($exception, $credential->exchange, 'accountSnapshotBalances');

            Log::debug('Exchange account balances unavailable for snapshot.', [
                'exchange' => $credential->exchange,
                'credential_id' => $credential->id,
                'error_type' => $failure->type->value,
            ]);
        }

        return AccountSnapshot::make(
            $credential->id,
            $credential->exchange,
            CcxtSupport::testnet($credential),
            new DateTimeImmutable('now', new DateTimeZone('UTC')),
            $markets,
            $balances,
            $balancesAvailable,
            $truncated,
        );
    }

    private function client(ExchangeCredential $credential): object
    {
        $options = CcxtSupport::exchangeOptions($credential);
        $client = CcxtSupport::createClient($credential->exchange, $options, $this->clientFactory, $this->timeoutMs);

        return CcxtSupport::configureSandbox($client, $credential);
    }

    /**
     * @param  array<string, mixed>  $rows
     * @return array{0: list<AccountMarket>, 1: bool}
     */
    private function mapMarkets(array $rows): array
    {
        $bySymbol = [];

        foreach ($rows as $row) {
            if (! is_array($row)) {
                continue;
            }

            $symbol = $row['symbol'] ?? null;

            if (! is_string($symbol) || $symbol === '') {
                continue;
            }

            if (! (bool) ($row['active'] ?? true)) {
                continue;
            }

            if (! (bool) ($row['spot'] ?? true)) {
                continue;
            }

            [$base, $quote] = $this->baseAndQuote($row, $symbol);

            if ($base === '' || $quote === '') {
                continue;
            }

            $limits = is_array($row['limits'] ?? null) ? $row['limits'] : [];
            $precision = is_array($row['precision'] ?? null) ? $row['precision'] : [];

            $bySymbol[$symbol] = AccountMarket::make(
                $symbol,
                $base,
                $quote,
                true,
                CcxtSupport::precisionToDecimals($precision['price'] ?? 8),
                CcxtSupport::precisionToDecimals($precision['amount'] ?? 8),
                $this->decimalOrNull($limits['amount']['min'] ?? null),
                $this->decimalOrNull($limits['cost']['min'] ?? null),
            );
        }

        ksort($bySymbol);

        $max = max(1, (int) config('trading.account_snapshot.max_markets', 300));
        $truncated = count($bySymbol) > $max;

        return [array_values(array_slice($bySymbol, 0, $max, true)), $truncated];
    }

    /**
     * @param  array<string, mixed>  $row
     * @return array{0: string, 1: string}
     */
    private function baseAndQuote(array $row, string $symbol): array
    {
        $base = is_string($row['base'] ?? null) ? $row['base'] : '';
        $quote = is_string($row['quote'] ?? null) ? $row['quote'] : '';

        if ($base !== '' && $quote !== '') {
            return [$base, $quote];
        }

        $parts = explode('/', $symbol);

        return [
            $base !== '' ? $base : (string) ($parts[0] ?? ''),
            $quote !== '' ? $quote : (string) ($parts[1] ?? ''),
        ];
    }

    /**
     * @param  array<string, mixed>  $balance
     * @return list<AccountBalance>
     */
    private function mapBalances(array $balance): array
    {
        $free = is_array($balance['free'] ?? null) ? $balance['free'] : [];
        $used = is_array($balance['used'] ?? null) ? $balance['used'] : [];
        $total = is_array($balance['total'] ?? null) ? $balance['total'] : [];

        $assets = array_values(array_unique(array_merge(
            array_keys($free),
            array_keys($used),
            array_keys($total),
        )));

        sort($assets);

        $balances = [];

        foreach ($assets as $asset) {
            if (! is_string($asset) || $asset === '') {
                continue;
            }

            $freeValue = Number::decimalString($free[$asset] ?? 0);
            $usedValue = Number::decimalString($used[$asset] ?? 0);
            $totalValue = Number::decimalString($total[$asset] ?? 0);

            if (
                Decimal::of($freeValue)->isZero()
                && Decimal::of($usedValue)->isZero()
                && Decimal::of($totalValue)->isZero()
            ) {
                continue;
            }

            $balances[] = AccountBalance::make($asset, $freeValue, $usedValue, $totalValue);
        }

        return $balances;
    }

    private function decimalOrNull(mixed $value): ?string
    {
        if ($value === null) {
            return null;
        }

        try {
            return Number::decimalString($value);
        } catch (Throwable) {
            return null;
        }
    }

    private function mapper(): ExchangeErrorMapper
    {
        return $this->mapper ?? new ExchangeErrorMapper;
    }
}
