<?php

namespace App\Domain\Support;

/**
 * The two validated asset segments of a canonical symbol.
 */
final class ParsedSymbol
{
    public function __construct(
        public readonly string $base,
        public readonly string $quote,
    ) {
    }

    public function canonical(): string
    {
        return $this->base.'/'.$this->quote;
    }
}
