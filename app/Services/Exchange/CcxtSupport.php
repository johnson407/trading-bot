<?php

namespace App\Services\Exchange;

use App\Domain\Exchange\Enums\ExchangeErrorType;
use App\Domain\Exchange\Exceptions\ExchangeException;
use App\Models\ExchangeCredential;

/**
 * Shared CCXT option and precision helpers. Credentials are read through the
 * model's encrypted casts so both the trading client and the read-only account
 * reader use the same decryption and testnet behaviour.
 */
final class CcxtSupport
{
    /** @return array<string, mixed> */
    public static function exchangeOptions(ExchangeCredential $credential): array
    {
        $options = [
            'apiKey' => (string) $credential->api_key,
            'secret' => (string) $credential->api_secret,
        ];

        if ($credential->passphrase !== null) {
            $options['password'] = (string) $credential->passphrase;
        }

        if (self::testnet($credential)) {
            $options['sandbox'] = true;
        }

        return $options;
    }

    /**
     * The global sandbox switch forces every credential onto testnet, matching
     * the Go engine's credential.Testnet || factory.Sandbox rule.
     */
    public static function testnet(ExchangeCredential $credential): bool
    {
        return $credential->testnet || (bool) config('trading.exchange.sandbox', false);
    }

    public static function precisionToDecimals(mixed $precision): int
    {
        if (is_int($precision)) {
            return max(0, $precision);
        }

        if (is_float($precision) && $precision > 0) {
            return max(0, (int) ceil(-log10($precision)));
        }

        if (is_numeric($precision) && (float) $precision > 0) {
            return max(0, (int) ceil(-log10((float) $precision)));
        }

        return 8;
    }

    /**
     * @param  array<string, mixed>  $options
     */
    public static function createClient(
        string $exchange,
        array $options,
        ?callable $clientFactory = null,
        ?int $timeoutMs = null,
    ): object {
        $options = array_merge([
            'enableRateLimit' => true,
            'rateLimit' => (int) config('trading.exchange.rate_limit_ms', 1000),
            'timeout' => $timeoutMs ?? (int) config('trading.exchange.timeout_ms', 10000),
        ], $options);

        if ($clientFactory !== null) {
            return ($clientFactory)($options);
        }

        $class = '\\ccxt\\'.strtolower($exchange);

        if (! class_exists($class)) {
            throw ExchangeException::make(
                ExchangeErrorType::Unsupported,
                $exchange,
                'construct',
                "CCXT exchange class [{$class}] is not available.",
            );
        }

        return new $class($options);
    }

    public static function configureSandbox(object $client, ExchangeCredential $credential): object
    {
        if (self::testnet($credential) && method_exists($client, 'set_sandbox_mode')) {
            $client->set_sandbox_mode(true);
        }

        return $client;
    }
}
