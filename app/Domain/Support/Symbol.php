<?php

namespace App\Domain\Support;

use InvalidArgumentException;

/**
 * Canonical trading-pair symbol handling.
 *
 * A symbol is exactly two alphanumeric asset segments separated by one slash,
 * in BASE/QUOTE order. Parsing trims surrounding whitespace and uppercases the
 * input before validating. Callers must never substitute a default quote asset
 * when parsing fails.
 */
final class Symbol
{
    private const PATTERN = '/^([A-Z0-9]{2,12})\/([A-Z0-9]{2,12})$/';

    public static function normalize(string $symbol): string
    {
        return self::parse($symbol)->canonical();
    }

    public static function parse(string $symbol): ParsedSymbol
    {
        $candidate = strtoupper(trim($symbol));

        if (preg_match(self::PATTERN, $candidate, $matches) !== 1) {
            throw new InvalidArgumentException(sprintf(
                'Invalid symbol "%s": expected BASE/QUOTE with 2-12 alphanumeric characters per asset.',
                $symbol,
            ));
        }

        $base = $matches[1];
        $quote = $matches[2];

        if ($base === $quote) {
            throw new InvalidArgumentException(sprintf(
                'Invalid symbol "%s": base and quote assets must differ.',
                $symbol,
            ));
        }

        return new ParsedSymbol($base, $quote);
    }

    public static function isValid(string $symbol): bool
    {
        try {
            self::parse($symbol);

            return true;
        } catch (InvalidArgumentException) {
            return false;
        }
    }

    public static function base(string $symbol): string
    {
        return self::parse($symbol)->base;
    }

    public static function quote(string $symbol): string
    {
        return self::parse($symbol)->quote;
    }

    /**
     * Binance spot symbols have no separator and use uppercase.
     */
    public static function binance(string $symbol): string
    {
        return str_replace('/', '', self::normalize($symbol));
    }

    /**
     * MAX market names have no separator and use lowercase.
     */
    public static function max(string $symbol): string
    {
        return strtolower(str_replace('/', '', self::normalize($symbol)));
    }
}
